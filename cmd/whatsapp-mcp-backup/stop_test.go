package main

import (
	"bufio"
	"context"
	"errors"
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

// These tests run the real launcher, built to start a real whatsapp-mcp, with a temporary HOME, the
// way launchd runs it. launchd stops a job by sending SIGTERM to the launcher, so the launcher must
// pass the signal on and not exit before its child has, or `launchctl kickstart -k` leaves the old
// backup running and holding the backup lock.

// buildLauncher builds whatsapp-mcp and a launcher that runs it, and returns the launcher's path.
func buildLauncher(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "whatsapp-mcp")
	out, err := exec.CommandContext(context.Background(), "go", "build", "-o", bin, "../..").CombinedOutput()
	require.NoError(t, err, string(out))
	launcher := filepath.Join(dir, "whatsapp-mcp-backup")
	out, err = exec.CommandContext(context.Background(), "go", "build", "-o", launcher,
		"-ldflags", "-X main.target="+bin, ".").CombinedOutput()
	require.NoError(t, err, string(out))
	return launcher
}

// stateDirIn returns the state directory whatsapp-mcp uses by default for home, creating it.
func stateDirIn(t *testing.T, home string) string {
	t.Helper()
	state := filepath.Join(home, "Library", "Application Support", "whatsapp-mcp")
	require.NoError(t, os.MkdirAll(state, 0o700))
	return state
}

// startLauncher starts the launcher with env added to its environment and returns it, a channel
// closed when it exits, and the PID of the whatsapp-mcp child it started. With ownGroup, the launcher
// leads a new process group, as a command run from a terminal does.
func startLauncher(t *testing.T, launcher string, ownGroup bool, env ...string) (cmd *exec.Cmd, done <-chan struct{}, child int) {
	t.Helper()
	cmd = exec.CommandContext(context.Background(), launcher)
	cmd.Env = append(os.Environ(), env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: ownGroup}
	require.NoError(t, cmd.Start())
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-exited })

	require.Eventually(t, func() bool {
		out, err := exec.CommandContext(context.Background(), "pgrep", "-P", strconv.Itoa(cmd.Process.Pid)).Output() //nolint:gosec // a PID
		if err != nil {
			return false
		}
		child, err = strconv.Atoi(strings.TrimSpace(string(out)))
		return err == nil
	}, 10*time.Second, 20*time.Millisecond, "the launcher did not start whatsapp-mcp")
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) }) // only the child this test started
	return cmd, exited, child
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	require.Eventually(t, func() bool { _, err := os.Stat(path); return err == nil },
		20*time.Second, 20*time.Millisecond, "%s never appeared", path)
}

// exitStatus waits up to d for the launcher to exit and returns its exit status.
func exitStatus(t *testing.T, cmd *exec.Cmd, done <-chan struct{}, d time.Duration) int {
	t.Helper()
	select {
	case <-done:
		return cmd.ProcessState.ExitCode()
	case <-time.After(d):
		t.Fatalf("the launcher did not exit within %s of SIGTERM", d)
		return 0
	}
}

func requireGone(t *testing.T, pid int) {
	t.Helper()
	require.Eventually(t, func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) },
		5*time.Second, 20*time.Millisecond, "whatsapp-mcp (%d) outlived the launcher", pid)
}

// holdLock holds an exclusive SQLite lock on the database at path until the test ends. The backup
// opens its database with a 30 second busy timeout and without its signal context, so it waits for
// the lock and does not stop on SIGTERM.
func holdLock(t *testing.T, path string) {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), "sqlite3", path)
	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = stdin.Close(); _ = cmd.Wait() })
	_, err = io.WriteString(stdin, "BEGIN EXCLUSIVE;\nSELECT 'locked';\n")
	require.NoError(t, err)
	line, err := bufio.NewReader(stdout).ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "locked\n", line)
}

// A backup that does not stop when asked is killed, so it cannot outlive the launcher and keep the
// backup lock from the next run.
func TestLauncherKillsABackupThatDoesNotStop(t *testing.T) {
	launcher := buildLauncher(t)
	home := t.TempDir()
	state := stateDirIn(t, home)
	backupFile := filepath.Join(state, "backup.sqlite")
	holdLock(t, backupFile)
	cmd, done, child := startLauncher(t, launcher, false, "HOME="+home)
	waitForFile(t, backupFile+".lock") // the backup holds its lock and waits for SQLite's

	require.NoError(t, cmd.Process.Signal(syscall.SIGTERM))
	require.Equal(t, 128+int(syscall.SIGKILL), exitStatus(t, cmd, done, stopWait+5*time.Second))
	requireGone(t, child)

	lock, err := os.OpenFile(backupFile+".lock", os.O_RDWR, 0o600)
	require.NoError(t, err)
	defer func() { _ = lock.Close() }()
	require.NoError(t, syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB), "the backup lock is still held")
}

// startTranscribing starts the launcher (see startLauncher) on a backup of the test fixture, and
// returns once the backup is transcribing a voice note with a stub ffmpeg that runs until killed.
func startTranscribing(t *testing.T, launcher string, ownGroup bool) (cmd *exec.Cmd, done <-chan struct{}, child int) {
	t.Helper()
	home := t.TempDir()
	state := stateDirIn(t, home)
	require.NoError(t, os.MkdirAll(filepath.Join(state, "models"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(state, "models", "ggml-large-v3-turbo.bin"), nil, 0o600))
	containers := filepath.Join(home, "Library", "Group Containers")
	require.NoError(t, os.MkdirAll(containers, 0o700))
	require.NoError(t, os.Symlink(storetest.Build(t), filepath.Join(containers, "group.net.whatsapp.WhatsApp.shared")))

	// A stub ffmpeg that runs until it is killed, so the backup is transcribing when SIGTERM arrives.
	stubs := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "ffmpeg.pid")
	//nolint:gosec // the stub must be executable
	require.NoError(t, os.WriteFile(filepath.Join(stubs, "ffmpeg"), []byte("#!/bin/sh\necho $$ > \"$STUB_PID\"; exec sleep 30\n"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(stubs, "whisper-cli"), []byte("#!/bin/sh\nexit 1\n"), 0o700)) //nolint:gosec // as above
	cmd, done, child = startLauncher(t, launcher, ownGroup, "HOME="+home, "STUB_PID="+pidFile,
		"PATH="+stubs+string(os.PathListSeparator)+os.Getenv("PATH"))
	waitForFile(t, pidFile)
	t.Cleanup(func() {
		if b, err := os.ReadFile(pidFile); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				_ = syscall.Kill(pid, syscall.SIGKILL) // only the stub this test started
			}
		}
	})
	return cmd, done, child
}

// A backup that stops when asked (here, mid-transcription) gets SIGTERM straight away and the
// launcher exits with it, well before the kill.
func TestLauncherPassesSIGTERMToTheBackup(t *testing.T) {
	cmd, done, child := startTranscribing(t, buildLauncher(t), false)

	start := time.Now()
	require.NoError(t, cmd.Process.Signal(syscall.SIGTERM))
	require.Equal(t, 0, exitStatus(t, cmd, done, stopWait), "the backup commits its copy, so the run is ok")
	require.Less(t, time.Since(start), 3*time.Second, "the launcher waited for the kill instead of passing the signal on")
	requireGone(t, child)
}

// A Ctrl-C in a terminal reaches every process in the foreground group, the backup included. The
// launcher must not pass SIGINT on as well, or the backup would see two signals and exit at once
// (status 130) instead of stopping cleanly, and it must not die of it either.
func TestLauncherLeavesCtrlCToTheBackup(t *testing.T) {
	cmd, done, child := startTranscribing(t, buildLauncher(t), true)

	require.NoError(t, syscall.Kill(-cmd.Process.Pid, syscall.SIGINT)) // the whole group, as a terminal does
	require.Equal(t, 0, exitStatus(t, cmd, done, stopWait), "one Ctrl-C is a clean stop")
	requireGone(t, child)
}
