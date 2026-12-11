package setup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v2"
)

func script(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "cmd.sh")
	require.NoError(t, os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o700)) //nolint:gosec // the script must be executable
	return p
}

func TestExecRunnerPassesArgsWithoutAShell(t *testing.T) {
	dir := t.TempDir()
	cmd := script(t, `pwd; for a in "$@"; do echo "[$a]"; done`)

	stdout, _, err := execRunner()(dir, cmd, "two words", "$(echo injected)", "a;b")
	require.NoError(t, err)
	require.Equal(t, dir+"\n[two words]\n[$(echo injected)]\n[a;b]\n", string(stdout))
}

func TestExecRunnerReturnsStderr(t *testing.T) {
	cmd := script(t, `echo out; echo "config is locked" >&2; exit 2`)

	stdout, stderr, err := execRunner()(t.TempDir(), cmd)
	require.Error(t, err)
	require.Equal(t, "out\n", string(stdout))
	require.Equal(t, "config is locked\n", string(stderr))
}

func TestCommandFuncIncludesOutputInErrors(t *testing.T) {
	cmd := script(t, `echo "Bootstrap failed: 5: Input/output error" >&2; exit 5`)

	err := commandFunc(cmd)("bootstrap", "gui/501", "/x.plist")
	require.ErrorContains(t, err, "Bootstrap failed: 5: Input/output error")
	require.ErrorContains(t, err, "exit status 5")
	require.NoError(t, commandFunc(script(t, "exit 0"))("bootout"))
}

func TestBinPathKeepsTheSymlinkTheUserRuns(t *testing.T) {
	dir := t.TempDir()
	cellar := filepath.Join(dir, "Cellar", "whatsapp-mcp", "1.0.0", "bin", "whatsapp-mcp")
	require.NoError(t, os.MkdirAll(filepath.Dir(cellar), 0o755))
	require.NoError(t, os.WriteFile(cellar, nil, 0o600))
	link := filepath.Join(dir, "bin", "whatsapp-mcp")
	require.NoError(t, os.MkdirAll(filepath.Dir(link), 0o755))
	require.NoError(t, os.Symlink(cellar, link))
	onPath := func(string) (string, error) { return link, nil }

	got, err := binPath("whatsapp-mcp", onPath)
	require.NoError(t, err)
	require.Equal(t, link, got, "run by name: the PATH entry, not the Cellar file it links to")

	got, err = binPath(link, onPath)
	require.NoError(t, err)
	require.Equal(t, link, got)
}

func TestBinPathMapsCellarToTheLinkedPath(t *testing.T) {
	got, err := binPath("/opt/homebrew/Cellar/whatsapp-mcp/1.0.0/bin/whatsapp-mcp", nil)
	require.NoError(t, err)
	require.Equal(t, "/opt/homebrew/bin/whatsapp-mcp", got, "the Cellar path changes on every upgrade")
}

func TestBinPathMakesRelativePathsAbsolute(t *testing.T) {
	wd, err := os.Getwd()
	require.NoError(t, err)

	got, err := binPath("./whatsapp-mcp", nil)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(wd, "whatsapp-mcp"), got)
}

func TestBinPathNotFound(t *testing.T) {
	_, err := binPath("whatsapp-mcp", func(string) (string, error) { return "", errors.New("not found") })
	require.ErrorContains(t, err, "whatsapp-mcp")
}

func TestLauncherSource(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir()) // macOS's temp dir is itself behind a symlink
	require.NoError(t, err)
	keg := filepath.Join(dir, "Cellar", "whatsapp-mcp", "1.0.0")
	resolved := filepath.Join(keg, "bin", "whatsapp-mcp")
	link := filepath.Join(dir, "bin", "whatsapp-mcp")
	for _, d := range []string{filepath.Dir(resolved), filepath.Dir(link), filepath.Join(keg, "libexec")} {
		require.NoError(t, os.MkdirAll(d, 0o755))
	}
	require.NoError(t, os.WriteFile(resolved, nil, 0o600))
	require.NoError(t, os.Symlink(resolved, link))

	require.Empty(t, launcherSource(link), "no launcher anywhere")

	libexec := filepath.Join(keg, "libexec", "whatsapp-mcp-backup")
	require.NoError(t, os.WriteFile(libexec, nil, 0o600))
	require.Equal(t, libexec, launcherSource(link), "Homebrew: the keg's libexec, found through the symlink")

	beside := filepath.Join(dir, "bin", "whatsapp-mcp-backup")
	require.NoError(t, os.WriteFile(beside, nil, 0o600))
	require.Equal(t, beside, launcherSource(link), "make install: beside the binary the user runs")
}

func TestExitErrorOnInterrupt(t *testing.T) {
	var exit cli.ExitCoder
	require.ErrorAs(t, exitError(fmt.Errorf("model: %w", context.Canceled)), &exit)
	require.Equal(t, 130, exit.ExitCode(), "the shell convention for a command stopped by Ctrl-C")
	require.Empty(t, exit.Error(), "setup has already said it stopped")

	require.ErrorAs(t, exitError(errors.New("2 steps failed")), &exit)
	require.Equal(t, 1, exit.ExitCode())
	require.Equal(t, "whatsapp-mcp setup: 2 steps failed", exit.Error())
	require.NoError(t, exitError(nil))
}

// A Ctrl-C in the terminal signals the whole foreground process group. Commands setup runs must be in
// their own group, or the signal would kill a `claude mcp add` between its remove and its add.
func TestCommandsRunOutsideTheTerminalsProcessGroup(t *testing.T) {
	cmd := script(t, `ps -o pgid= -p $$`)
	own := fmt.Sprint(syscall.Getpgrp())

	stdout, _, err := execRunner()(t.TempDir(), cmd)
	require.NoError(t, err)
	require.NotEqual(t, own, strings.TrimSpace(string(stdout)))

	out := filepath.Join(t.TempDir(), "pgid")
	require.NoError(t, commandFunc(script(t, `ps -o pgid= -p $$ > "$1"`))(out))
	require.NotEqual(t, own, strings.TrimSpace(readFile(t, out)))
}

func TestCommandsTimeOut(t *testing.T) {
	old := commandTimeout
	commandTimeout = 200 * time.Millisecond
	t.Cleanup(func() { commandTimeout = old })
	hung := script(t, `exec sleep 30`)

	start := time.Now()
	_, _, err := execRunner()(t.TempDir(), hung)
	require.ErrorContains(t, err, "did not finish within 200ms")
	require.Less(t, time.Since(start), 5*time.Second)

	start = time.Now()
	require.ErrorContains(t, commandFunc(hung)(), "did not finish within 200ms")
	require.Less(t, time.Since(start), 5*time.Second)
}

// deadline is a context whose deadline passes when the test calls expire, rather than at a set time.
type deadline struct {
	context.Context
	done chan struct{}
}

func (d *deadline) Done() <-chan struct{} { return d.done }

func (d *deadline) Err() error {
	select {
	case <-d.done:
		return context.DeadlineExceeded
	default:
		return nil
	}
}

func (d *deadline) expire() { close(d.done) }

// TestCommandsTimeOutKillTheGroup ends a command only once its grandchild is running, so the check
// that the grandchild is killed does not depend on how fast the command starts.
func TestCommandsTimeOutKillTheGroup(t *testing.T) {
	old := commandTimeout
	commandTimeout = 200 * time.Millisecond
	t.Cleanup(func() { commandTimeout = old })
	// The child sleeps in a grandchild that holds stdout open, as a hung claude helper might. It
	// writes the grandchild's PID to the file named by its first argument.
	hung := script(t, `sleep 30 & echo $! > "$1"; wait`)

	for name, run := range map[string]func(pidFile string) error{
		"execRunner": func(pidFile string) error {
			_, _, err := execRunner()(t.TempDir(), hung, pidFile)
			return err
		},
		"commandFunc": func(pidFile string) error { return commandFunc(hung)(pidFile) },
	} {
		t.Run(name, func(t *testing.T) {
			d := &deadline{Context: context.Background(), done: make(chan struct{})}
			oldCtx := commandContext
			commandContext = func() (context.Context, context.CancelFunc) { return d, func() {} }
			t.Cleanup(func() { commandContext = oldCtx })

			pidFile := filepath.Join(t.TempDir(), "pid")
			errc := make(chan error, 1)
			go func() { errc <- run(pidFile) }()
			written := func() bool { b, err := os.ReadFile(pidFile); return err == nil && strings.HasSuffix(string(b), "\n") }
			if !assert.Eventually(t, written, 10*time.Second, 10*time.Millisecond, "the command never wrote its grandchild's PID") {
				d.expire()
				t.Fatal(<-errc)
			}

			start := time.Now()
			d.expire()
			select {
			case err := <-errc:
				require.ErrorContains(t, err, "did not finish within 200ms")
			case <-time.After(5 * time.Second):
				t.Fatal("the command was not stopped when its deadline passed")
			}
			require.Less(t, time.Since(start), 5*time.Second)
			requireGone(t, pidFile)
		})
	}
}

// requireGone fails unless the process whose PID is in pidFile has exited: the timeout must kill
// the command's whole process group, not leave its children running.
func requireGone(t *testing.T, pidFile string) {
	t.Helper()
	pid, err := strconv.Atoi(strings.TrimSpace(readFile(t, pidFile)))
	require.NoError(t, err)
	// Orphans are reaped by launchd, so allow a moment before the PID disappears.
	gone := func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }
	if !assert.Eventually(t, gone, 5*time.Second, 50*time.Millisecond, "grandchild %d still running", pid) {
		_ = syscall.Kill(pid, syscall.SIGKILL) // only the sleep this test started
	}
}

func TestAnnounceStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	r, w, err := os.Pipe()
	require.NoError(t, err)
	t.Cleanup(func() { _ = r.Close() })
	require.NoError(t, r.SetReadDeadline(time.Now().Add(5*time.Second)))
	announceStop(ctx, w)
	cancel()
	buf := make([]byte, 100)
	n, err := r.Read(buf)
	require.NoError(t, err)
	require.Equal(t, "\nStopping after the current command...\n", string(buf[:n]))

	quiet, stopQuiet := context.WithCancel(context.Background())
	release := announceStop(quiet, w)
	release()
	stopQuiet()
	require.NoError(t, w.Close())
	n, _ = r.Read(buf)
	require.Zero(t, n, "nothing is printed once setup has finished")
}
