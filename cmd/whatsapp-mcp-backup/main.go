// Command whatsapp-mcp-backup is the tiny, stable program launchd runs hourly. macOS ties the Full
// Disk Access grant to the exact file, and `make install` rebuilds whatsapp-mcp, so the grant lives
// on this launcher, which is built once and never rebuilt by an install. It runs
// `whatsapp-mcp backup` and takes no input from flags or the environment.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
)

// target is the absolute path of whatsapp-mcp, set at build time with
// -ldflags "-X main.target=<path>". It is deliberately not configurable at run time.
var target string

// stopWait is how long the launcher waits for whatsapp-mcp to exit after passing on SIGTERM, before
// killing it. launchd SIGKILLs the job a few seconds after asking it to stop (measured on macOS: about
// 8 seconds after `launchctl kickstart -k`, about 5 after `launchctl bootout`), so this is shorter, and
// the launcher's own kill fires first.
const stopWait = 4 * time.Second

// replaceAdvice says how to replace a launcher that cannot run its target. A new launcher has no
// Full Disk Access grant, so the advice includes granting it again.
const replaceAdvice = "delete this launcher, run `whatsapp-mcp setup` again, and give the new launcher Full Disk Access."

// run spawns target with args as a child and returns its exit code. It spawns rather than exec's
// because the child must inherit this process's Full Disk Access responsibility; exec would
// replace this process and make whatsapp-mcp itself the responsible, ungranted, process.
//
// The child stays in the launcher's process group. Two things keep it from outliving the launcher:
// the launcher passes SIGTERM on and kills the child after stopWait, and if launchd SIGKILLs the
// launcher first, launchd kills the job's whole process group, the child included.
func run(target string, args []string, stdout, stderr io.Writer) int {
	if target == "" {
		_, _ = fmt.Fprintln(stderr, "whatsapp-mcp-backup: target not set: this launcher was built without -X main.target, so "+
			replaceAdvice)
		return 1
	}
	if _, err := os.Stat(target); err != nil {
		_, _ = fmt.Fprintf(stderr, "whatsapp-mcp-backup: target %s not found. Put whatsapp-mcp back at that path, or %s\n",
			target, replaceAdvice)
		return 1
	}
	// Catch signals before starting the child, so none can kill the launcher and orphan it. SIGINT is
	// caught and dropped, not passed on: Ctrl-C in a terminal already reaches the child through the
	// shared process group, and a second copy would make the child exit at once instead of cleanly.
	// It is caught rather than ignored, because an ignored signal stays ignored in the child.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM)
	defer signal.Stop(signals)
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)

	cmd := exec.CommandContext(context.Background(), target, args...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Start(); err != nil {
		_, _ = fmt.Fprintf(stderr, "whatsapp-mcp-backup: run %s: %v\n", target, err)
		return 1
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	// launchd stops the job by sending SIGTERM to this process only. Pass each one on, and kill the
	// child if it is still running stopWait after the first, so it never outlives the launcher
	// holding the backup lock.
	var kill <-chan time.Time
	for {
		select {
		case sig := <-signals:
			_ = cmd.Process.Signal(sig)
			if kill == nil {
				kill = time.After(stopWait)
			}
		case <-interrupts:
		case <-kill:
			_ = cmd.Process.Kill()
		case err := <-done:
			return exitCode(err, target, stderr)
		}
	}
}

// exitCode turns the child's exit into the launcher's: the same status, or 128 plus the signal number
// if a signal ended it, as a shell reports it.
func exitCode(err error, target string, stderr io.Writer) int {
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exitErr):
		if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal())
		}
		return exitErr.ExitCode()
	default:
		_, _ = fmt.Fprintf(stderr, "whatsapp-mcp-backup: run %s: %v\n", target, err)
		return 1
	}
}

func main() {
	os.Exit(run(target, []string{"backup"}, os.Stdout, os.Stderr))
}
