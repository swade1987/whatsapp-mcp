package common

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const helperEnv = "WHATSAPP_MCP_SIGNAL_HELPER"

// TestSignalHelper is not a test: the tests below run the test binary as a child process in this
// mode, so they can signal it and watch how it exits. It cancels on the first signal, prints a line
// when it starts and when its context is canceled, then hangs like a command stuck shutting down.
func TestSignalHelper(t *testing.T) {
	mode := os.Getenv(helperEnv)
	if mode == "" {
		t.Skip("only runs as a child of the signal tests")
	}
	newContext := SignalContext
	if mode == "exit" {
		newContext = SignalContextExitOnSecond
	}
	ctx, stop := newContext(context.Background())
	defer stop()
	fmt.Println("ready")
	<-ctx.Done()
	fmt.Println("canceled")
	time.Sleep(time.Second) // then finishes its work and exits 0, unless a second signal ended it
}

// runHelper starts the helper, sends sig twice (the second after the first has canceled the
// context) and returns how the helper exited.
func runHelper(t *testing.T, mode string, sig syscall.Signal) error {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), os.Args[0], "-test.run=^TestSignalHelper$") //nolint:gosec // this test binary
	cmd.Env = append(os.Environ(), helperEnv+"="+mode)
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	lines := bufio.NewScanner(stdout)

	require.True(t, lines.Scan())
	require.Equal(t, "ready", lines.Text())
	require.NoError(t, cmd.Process.Signal(sig))
	require.True(t, lines.Scan())
	require.Equal(t, "canceled", lines.Text(), "the first signal must cancel the context")
	require.NoError(t, cmd.Process.Signal(sig))
	return cmd.Wait()
}

// A second Ctrl-C must not kill setup: it may be between `claude mcp remove` and `claude mcp add`,
// and exiting there would lose the user's registration.
func TestSignalContextSurvivesASecondSignal(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			require.NoError(t, runHelper(t, "ignore", sig), "the helper must finish and exit 0")
		})
	}
}

// serve and backup can hang while stopping (a transcription in progress, say), so a second Ctrl-C
// must end them at once, with the status a shell reports for a process killed by that signal.
func TestSignalContextExitOnSecondExits(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			start := time.Now()
			err := runHelper(t, "exit", sig)
			var exit *exec.ExitError
			require.True(t, errors.As(err, &exit), "want an exit status, got %v", err)
			require.Equal(t, 128+int(sig), exit.ExitCode())
			require.Less(t, time.Since(start), 900*time.Millisecond, "it must not wait for the hang to end")
		})
	}
}
