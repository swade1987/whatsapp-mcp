package common

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

// SignalContext returns a context canceled by the first Ctrl-C (SIGINT) or SIGTERM. Until stop is
// called, later signals are caught and ignored rather than killing the process, so a command can
// finish what it is doing and report it. setup relies on this: exiting between `claude mcp remove`
// and `claude mcp add` would lose the user's registration.
func SignalContext() (ctx context.Context, stop context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}
