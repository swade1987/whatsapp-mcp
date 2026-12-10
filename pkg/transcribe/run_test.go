package transcribe

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pidIn reads the PID a test script wrote to path, waiting for it to appear.
func pidIn(t *testing.T, path string) int {
	t.Helper()
	var pid int
	require.Eventually(t, func() bool {
		b, err := os.ReadFile(path)
		if err != nil {
			return false
		}
		pid, err = strconv.Atoi(strings.TrimSpace(string(b)))
		return err == nil
	}, 5*time.Second, 10*time.Millisecond)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) }) // only the sleep this test started
	return pid
}

func gone(pid int) func() bool {
	return func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }
}

// runCanceled starts the script body through run, cancels it once the script has written a PID to
// the file named by its first argument, and returns that PID and how long run took to return after
// the cancel.
func runCanceled(t *testing.T, body string) (pid int, took time.Duration) {
	t.Helper()
	script := filepath.Join(t.TempDir(), "tool")
	writeScript(t, script, body)
	pidFile := filepath.Join(t.TempDir(), "pid")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := run(ctx, script, pidFile); done <- err }()

	pid = pidIn(t, pidFile)
	start := time.Now()
	cancel()
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(10 * time.Second):
		t.Fatal("run did not return after its context was canceled")
	}
	return pid, time.Since(start)
}

// Canceling a transcription (serve or backup stopping) must stop the tool and everything it
// started, not leave a child running with the tool's output still open.
func TestRunKillsTheToolsProcessGroup(t *testing.T) {
	pid, took := runCanceled(t, `sleep 30 & echo $! > "$1"; wait`)
	assert.Less(t, took, 3*time.Second)
	assert.Eventually(t, gone(pid), 5*time.Second, 20*time.Millisecond, "the tool's child %d is still running", pid)
}

// A descendant that left the tool's process group survives the kill. run must still return
// promptly rather than wait for it to close the tool's output.
func TestRunDoesNotWaitForAnEscapedDescendant(t *testing.T) {
	// perl writes its PID only once it has left the group, so the cancel cannot arrive before that.
	_, took := runCanceled(t, `perl -e 'setpgrp(0, 0); open(my $f, ">", $ARGV[0]) or die; print $f $$; close $f; sleep 30' "$1" & wait`)
	assert.Less(t, took, 3*time.Second)
}
