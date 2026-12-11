package setup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	pkgsetup "github.com/swade1987/whatsapp-mcp/pkg/setup"
)

// execRunner runs commands directly, never through a shell, with no input, and returns what they
// wrote to standard output and standard error separately so errors can quote stderr. Commands are not
// canceled by Ctrl-C: setup stops between steps instead, so a remove-then-add is never cut in half.
func execRunner() pkgsetup.Runner {
	return func(dir, name string, args ...string) (stdout, stderr []byte, err error) {
		var out, errOut bytes.Buffer
		err = run(dir, name, args, func(cmd *exec.Cmd) { cmd.Stdout, cmd.Stderr = &out, &errOut })
		return out.Bytes(), errOut.Bytes(), err
	}
}

// commandFunc returns a function that runs the program at path with args, without a shell. A failure's
// error includes everything the program printed. Like execRunner, it is not canceled by Ctrl-C.
func commandFunc(path string) func(args ...string) error {
	return func(args ...string) error {
		var out bytes.Buffer
		err := run("", path, args, func(cmd *exec.Cmd) { cmd.Stdout, cmd.Stderr = &out, &out })
		if err != nil {
			if msg := strings.TrimSpace(out.String()); msg != "" {
				return fmt.Errorf("%s %s: %s: %w", filepath.Base(path), strings.Join(args, " "), msg, err)
			}
			return fmt.Errorf("%s %s: %w", filepath.Base(path), strings.Join(args, " "), err)
		}
		return nil
	}
}

// ownProcessGroup starts a command in a process group of its own. Ctrl-C in a terminal signals the
// whole foreground group, so without this it would kill claude or launchctl part-way through a step.
func ownProcessGroup() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }

// binPath is the absolute path MCP clients should run: the one the user ran (arg0, found on PATH if
// it has no slash). Symlinks are not resolved, because Homebrew's bin/whatsapp-mcp links into a
// versioned Cellar directory that every upgrade replaces. If arg0 is itself inside a Cellar, the
// stable linked path <prefix>/bin/<name> is used instead.
func binPath(arg0 string, lookPath func(string) (string, error)) (string, error) {
	path := arg0
	if !strings.Contains(arg0, "/") {
		found, err := lookPath(arg0)
		if err != nil {
			return "", fmt.Errorf("find %s on PATH: %w", arg0, err)
		}
		path = found
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if prefix, _, ok := strings.Cut(path, "/Cellar/"); ok {
		return filepath.Join(prefix, "bin", filepath.Base(path)), nil
	}
	return path, nil
}

const launcherName = "whatsapp-mcp-backup"

// launcherSource finds the backup launcher to install: beside bin (make install puts it there), or
// beside or in ../libexec of the file bin links to (Homebrew installs it in the keg's libexec).
// It returns "" if there is none.
func launcherSource(bin string) string {
	dirs := []string{filepath.Dir(bin)}
	if resolved, err := filepath.EvalSymlinks(bin); err == nil {
		dirs = append(dirs, filepath.Dir(resolved), filepath.Join(filepath.Dir(resolved), "..", "libexec"))
	}
	for _, dir := range dirs {
		p := filepath.Join(dir, launcherName)
		// Only checked, never opened; p is beside the binary being run.
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() { //nolint:gosec // see above
			return filepath.Clean(p)
		}
	}
	return ""
}

// hasFullDiskAccess reports whether this process may open WhatsApp's database. Only a permission error
// counts as no: a missing database is a different problem, which serve reports.
func hasFullDiskAccess(containerDir string) func() bool {
	return func() bool {
		f, err := os.Open(filepath.Join(containerDir, "ChatStorage.sqlite"))
		if err != nil {
			return !errors.Is(err, fs.ErrPermission)
		}
		_ = f.Close()
		return true
	}
}

// commandTimeout bounds each claude or launchctl command, so a hung one cannot hang setup. It is
// generous because `claude mcp get` starts every configured server to check its health.
var commandTimeout = 2 * time.Minute

// commandContext returns the context each command runs under: one that ends after commandTimeout.
// Tests replace it to end the command at a moment they choose.
var commandContext = func() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), commandTimeout)
}

// run runs name with args without a shell, in its own process group (see ownProcessGroup), with
// output going wherever setOutput points it. Ctrl-C does not cancel it, since setup stops between
// steps instead, but a command that outlives commandTimeout is killed with its whole group.
func run(dir, name string, args []string, setOutput func(*exec.Cmd)) error {
	ctx, cancel := commandContext()
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.SysProcAttr = ownProcessGroup()
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second // stop waiting for output a killed grandchild may still hold open
	setOutput(cmd)
	err := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("did not finish within %s, so it was stopped: %w", commandTimeout, err)
	}
	return err
}

// announceStop prints a notice to w when ctx is canceled (the first Ctrl-C), so the user knows setup
// heard it and is finishing the command in progress. Call release once setup is done, so a context
// canceled afterwards prints nothing.
func announceStop(ctx context.Context, w io.Writer) (release func() bool) {
	return context.AfterFunc(ctx, func() {
		_, _ = fmt.Fprintln(w, "\nStopping after the current command...")
	})
}
