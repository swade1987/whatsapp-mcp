package common

import (
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A second Ctrl-C must not kill the process: setup may be between `claude mcp remove` and
// `claude mcp add`, and exiting there would lose the user's registration.
func TestSignalContextSurvivesASecondInterrupt(t *testing.T) {
	ctx, stop := SignalContext()
	defer stop()

	require.NoError(t, syscall.Kill(os.Getpid(), syscall.SIGINT))
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the first interrupt did not cancel the context")
	}
	require.NoError(t, syscall.Kill(os.Getpid(), syscall.SIGINT))
	time.Sleep(300 * time.Millisecond) // the process would have exited by now
}
