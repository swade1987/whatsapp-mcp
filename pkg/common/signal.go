package common

import (
	"context"
	"os"
	"os/signal"
	"sync"
	"syscall"
)

// SignalContext returns a context canceled by the first Ctrl-C (SIGINT) or SIGTERM. Until stop is
// called, later signals are caught and ignored rather than killing the process, so a command can
// finish what it is doing and report it. setup relies on this: exiting between `claude mcp remove`
// and `claude mcp add` would lose the user's registration.
func SignalContext(parent context.Context) (ctx context.Context, stop context.CancelFunc) {
	return signalContext(parent, nil)
}

// SignalContextExitOnSecond is SignalContext for commands that are safe to kill: the first signal
// cancels the context so the command can stop cleanly, and a second one ends the process at once
// with status 128 plus the signal number (130 for Ctrl-C), so a command stuck while stopping can
// still be stopped from a terminal.
func SignalContextExitOnSecond(parent context.Context) (ctx context.Context, stop context.CancelFunc) {
	return signalContext(parent, func(sig syscall.Signal) { os.Exit(128 + int(sig)) })
}

// signalContext cancels the returned context on the first signal and passes each later one to
// onLater, or ignores it if onLater is nil. One channel sees every signal, so the first can never be
// mistaken for a second.
func signalContext(parent context.Context, onLater func(syscall.Signal)) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		first := true
		for {
			select {
			case sig := <-signals:
				switch {
				case first:
					first = false
					cancel()
				case onLater != nil:
					onLater(sig.(syscall.Signal))
				}
			case <-done:
				return
			}
		}
	}()
	var once sync.Once
	return ctx, func() {
		once.Do(func() {
			signal.Stop(signals)
			close(done)
		})
		cancel()
	}
}
