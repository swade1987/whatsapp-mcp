package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const backupArg = "backup"

func script(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "target.sh")
	require.NoError(t, os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o700)) //nolint:gosec // the script must be executable
	return p
}

func TestRunPassesArgsAndExitCode(t *testing.T) {
	target := script(t, `echo "args:$*"; echo err >&2; exit 3`)
	var out, errOut bytes.Buffer
	code := run(target, []string{backupArg}, &out, &errOut)
	require.Equal(t, 3, code)
	require.Contains(t, out.String(), "args:backup")
	require.Contains(t, errOut.String(), "err")
}

func TestRunMissingTarget(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope")
	var out, errOut bytes.Buffer
	code := run(missing, []string{backupArg}, &out, &errOut)
	require.Equal(t, 1, code)
	require.Contains(t, errOut.String(), missing)
	require.Contains(t, errOut.String(), "whatsapp-mcp setup", "the fix works for Homebrew and make install alike")
	require.NotContains(t, errOut.String(), "make backup-agent", "Homebrew users have no Makefile")
}

func TestRunUnsetTarget(t *testing.T) {
	var out, errOut bytes.Buffer
	require.Equal(t, 1, run("", []string{backupArg}, &out, &errOut))
	require.Contains(t, errOut.String(), "target not set")
	require.NotContains(t, errOut.String(), "make backup-agent")
}
