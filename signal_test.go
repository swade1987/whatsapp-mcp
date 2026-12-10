package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/swade1987/whatsapp-mcp/pkg/store/storetest"
)

// These tests check which rule each command follows for a second Ctrl-C (see common.SignalContext):
// setup must finish the command in progress, and serve and backup must exit at once. Each runs the
// real binary with stub programs first on PATH, and a temporary HOME and state directory.

func buildBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "whatsapp-mcp")
	out, err := exec.CommandContext(context.Background(), "go", "build", "-o", bin, ".").CombinedOutput()
	require.NoError(t, err, string(out))
	return bin
}

// stubs writes each script into a new directory and returns a PATH that puts it first.
func stubs(t *testing.T, scripts map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range scripts {
		//nolint:gosec // the stub must be executable
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o700))
	}
	return dir + string(os.PathListSeparator) + os.Getenv("PATH")
}

// waitFor waits until the file at path contains want.
func waitFor(t *testing.T, path, want string) {
	t.Helper()
	require.Eventually(t, func() bool {
		b, err := os.ReadFile(path)
		return err == nil && strings.Contains(string(b), want)
	}, 20*time.Second, 20*time.Millisecond, "%s never contained %q", path, want)
}

// exitWithin waits up to d for cmd to exit and returns its exit status, failing if it is still
// running then. done must be closed when cmd.Wait returns.
func exitWithin(t *testing.T, cmd *exec.Cmd, done <-chan struct{}, d time.Duration) int {
	t.Helper()
	select {
	case <-done:
		return cmd.ProcessState.ExitCode()
	case <-time.After(d):
		_ = cmd.Process.Kill()
		<-done
		t.Fatalf("%s did not exit within %s of the second signal", cmd.Args[1], d)
		return 0
	}
}

func start(t *testing.T, cmd *exec.Cmd) <-chan struct{} {
	t.Helper()
	require.NoError(t, cmd.Start())
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-done })
	return done
}

// A second Ctrl-C during `claude mcp add` must not stop setup until the add has finished, or the
// user's Claude Code entry is lost: it was removed a moment before.
func TestSetupFinishesTheCommandOnASecondInterrupt(t *testing.T) {
	bin := buildBinary(t)
	log := filepath.Join(t.TempDir(), "claude.log")
	path := stubs(t, map[string]string{"claude": `
case "$1 $2" in
"mcp get") printf 'whatsapp:\n  Scope: User config (available in all your projects)\n  Command: /old/whatsapp-mcp\n  Args: serve\n' ;;
"mcp remove") echo removed >> "$STUB_LOG" ;;
"mcp add") echo adding >> "$STUB_LOG"; sleep 2; echo added >> "$STUB_LOG" ;;
esac`})
	// Let the stub finish before its temp dir is removed.
	t.Cleanup(func() { waitFor(t, log, "added") })

	cmd := exec.CommandContext(context.Background(), bin, "setup",
		"--client", "claude-code", "--skip-model", "--skip-backup")
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir(), "PATH="+path, "STUB_LOG="+log)
	done := start(t, cmd)

	waitFor(t, log, "adding")
	require.NoError(t, cmd.Process.Signal(syscall.SIGINT))
	time.Sleep(200 * time.Millisecond)
	require.NoError(t, cmd.Process.Signal(syscall.SIGINT))
	require.Equal(t, 130, exitWithin(t, cmd, done, 10*time.Second))

	b, err := os.ReadFile(log)
	require.NoError(t, err)
	require.Equal(t, "removed\nadding\nadded\n", string(b), "setup exited before the entry was added back")
}

// hungTranscriber returns stub ffmpeg and whisper-cli that never finish: the stub ffmpeg leaves a
// grandchild holding its output open, so waiting for it outlasts the kill that cancellation sends.
// The grandchild's PID is written to the returned file, and killed when the test ends.
func hungTranscriber(t *testing.T) (path, pidFile string) {
	t.Helper()
	pidFile = filepath.Join(t.TempDir(), "ffmpeg.pid")
	path = stubs(t, map[string]string{
		"ffmpeg":      `sleep 30 & echo $! > "$STUB_PID"; wait`,
		"whisper-cli": `exit 1`,
	})
	t.Cleanup(func() {
		if b, err := os.ReadFile(pidFile); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				_ = syscall.Kill(pid, syscall.SIGKILL) // only the sleep this test started
			}
		}
	})
	return path, pidFile
}

// stateDir returns a temporary state directory holding a stand-in Whisper model, so the transcriber
// runs the stubs. The real model is never read.
func stateDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "models"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "models", "ggml-large-v3-turbo.bin"), nil, 0o600))
	return dir
}

// interruptTwice sends SIGINT, checks the command is still running (stuck, as the stubs make it),
// then sends SIGINT again and returns the exit status.
func interruptTwice(t *testing.T, cmd *exec.Cmd, done <-chan struct{}) int {
	t.Helper()
	require.NoError(t, cmd.Process.Signal(syscall.SIGINT))
	select {
	case <-done:
		t.Fatalf("%s exited on the first signal, so this test cannot tell the rules apart", cmd.Args[1])
	case <-time.After(500 * time.Millisecond):
	}
	require.NoError(t, cmd.Process.Signal(syscall.SIGINT))
	return exitWithin(t, cmd, done, 5*time.Second)
}

func TestBackupExitsOnASecondInterrupt(t *testing.T) {
	bin := buildBinary(t)
	path, pidFile := hungTranscriber(t)
	cmd := exec.CommandContext(context.Background(), bin, "backup",
		"--container-dir", storetest.Build(t), "--state-dir", stateDir(t))
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir(), "PATH="+path, "STUB_PID="+pidFile)
	done := start(t, cmd)

	waitFor(t, pidFile, "\n") // transcription has started
	require.Equal(t, 130, interruptTwice(t, cmd, done))
}

func TestServeExitsOnASecondInterrupt(t *testing.T) {
	bin := buildBinary(t)
	path, pidFile := hungTranscriber(t)
	cmd := exec.CommandContext(context.Background(), bin, "serve",
		"--container-dir", storetest.Build(t), "--state-dir", stateDir(t))
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir(), "PATH="+path, "STUB_PID="+pidFile)
	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	done := start(t, cmd)

	// Read a chat with a voice note, so serve is transcribing when the signals arrive.
	send := func(msg string) {
		_, err := io.WriteString(stdin, msg+"\n")
		require.NoError(t, err)
	}
	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18",` +
		`"capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
	_, err = bufio.NewReader(stdout).ReadString('\n')
	require.NoError(t, err)
	send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	send(fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_chat","arguments":{"chat_id":%d}}}`,
		storetest.ChatDirect))

	waitFor(t, pidFile, "\n")
	require.Equal(t, 130, interruptTwice(t, cmd, done))
}
