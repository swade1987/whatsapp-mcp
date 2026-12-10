package draft

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"time"
)

// hidIdleTime matches IOHIDSystem's HIDIdleTime property in ioreg's output.
var hidIdleTime = regexp.MustCompile(`"HIDIdleTime" = (\d+)`)

// IdleSeconds returns how long ago the Mac last had keyboard or mouse input,
// from IOHIDSystem's HIDIdleTime (nanoseconds), read with ioreg.
func IdleSeconds() (float64, error) { return idleSecondsWith(runStdout) }

// idleSecondsWith runs ioreg with run and parses its output. ioreg is named by
// its absolute path so nothing earlier on PATH can stand in for it.
func idleSecondsWith(run func(name string, args ...string) ([]byte, error)) (float64, error) {
	out, err := run("/usr/sbin/ioreg", "-c", "IOHIDSystem", "-d", "4")
	if err != nil {
		return 0, fmt.Errorf("run ioreg: %w", err)
	}
	return parseIdle(out)
}

// runStdout runs a program with a 5 s timeout and returns its standard output.
func runStdout(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).Output()
}

// parseIdle reads the first HIDIdleTime in ioreg output as seconds.
func parseIdle(out []byte) (float64, error) {
	m := hidIdleTime.FindSubmatch(out)
	if m == nil {
		return 0, errors.New("ioreg output has no HIDIdleTime")
	}
	ns, err := strconv.ParseUint(string(m[1]), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse HIDIdleTime: %w", err)
	}
	return float64(ns) / 1e9, nil
}
