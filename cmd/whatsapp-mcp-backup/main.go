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
)

// target is the absolute path of whatsapp-mcp, set at build time with
// -ldflags "-X main.target=<path>". It is deliberately not configurable at run time.
var target string

// replaceAdvice says how to replace a launcher that cannot run its target. A new launcher has no
// Full Disk Access grant, so the advice includes granting it again.
const replaceAdvice = "delete this launcher, run `whatsapp-mcp setup` again, and give the new launcher Full Disk Access."

// run spawns target with args as a child and returns its exit code. It spawns rather than exec's
// because the child must inherit this process's Full Disk Access responsibility; exec would
// replace this process and make whatsapp-mcp itself the responsible, ungranted, process.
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
	cmd := exec.CommandContext(context.Background(), target, args...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exitErr):
		return exitErr.ExitCode()
	default:
		_, _ = fmt.Fprintf(stderr, "whatsapp-mcp-backup: run %s: %v\n", target, err)
		return 1
	}
}

func main() {
	os.Exit(run(target, []string{"backup"}, os.Stdout, os.Stderr))
}
