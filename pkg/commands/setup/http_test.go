package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/swade1987/whatsapp-mcp/pkg/localhttp"
	pkgsetup "github.com/swade1987/whatsapp-mcp/pkg/setup"
)

// macOS27 is the first macOS that calls the drafting permission System & App Protection Override.
const macOS27 = "27.3"

// testAddJSON is the add-json argument setup gives claude for testBin.
const testAddJSON = `{"type":"http","url":"http://127.0.0.1:47613/mcp","headersHelper":"'` + testBin + `' headers"}`

func serverTarget() string { return fmt.Sprintf("gui/%d/%s", os.Getuid(), pkgsetup.ServerAgentLabel) }

func (f *fixture) serverLauncher() string { return localhttp.LauncherPath(f.opts.StateDir) }

func (f *fixture) cursorConfig() string { return filepath.Join(f.env.Home, ".cursor", "mcp.json") }

// launchctlRan reports whether launchctl was run with exactly args.
func (f *fixture) launchctlRan(args ...string) bool {
	return slices.ContainsFunc(f.launchd, func(call []string) bool { return slices.Equal(call, args) })
}

// golden compares out, with the home directory and user ID written as placeholders, to testdata/name.
// Set UPDATE_GOLDEN=1 to rewrite the file instead.
func golden(t *testing.T, f *fixture, name, out string) {
	t.Helper()
	out = strings.ReplaceAll(out, f.env.Home, "<home>")
	out = strings.ReplaceAll(out, fmt.Sprintf("gui/%d/", os.Getuid()), "gui/<uid>/")
	path := filepath.Join("testdata", name)
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		require.NoError(t, os.WriteFile(path, []byte(out), 0o600))
	}
	require.Equal(t, readFile(t, path), out)
}

// firstRunFixture is a Mac with all three clients, the model already downloaded, and a terminal without Accessibility.
func firstRunFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.install("Claude.app")
	f.install("Cursor.app")
	f.presentModel()
	f.env.Trusted = func() bool { return false }
	return f
}

// TestRunStdioMatchesEarlierReleases: --stdio prints what setup printed before HTTP became the
// default (the golden file was captured from that release), and unloads the server job.
func TestRunStdioMatchesEarlierReleases(t *testing.T) {
	f := firstRunFixture(t)
	f.opts.Stdio = true

	require.NoError(t, f.run())
	golden(t, f, "stdio-first-run.golden", f.out.String())
	require.True(t, f.launchctlRan("bootout", serverTarget()), "the server job is unloaded so two servers do not run: %v", f.launchd)
	require.False(t, slices.ContainsFunc(f.launchd, func(c []string) bool { return c[0] == "kickstart" }))
	require.NoFileExists(t, f.serverLauncher())
	require.NoFileExists(t, localhttp.TokenPath(f.opts.StateDir))
	require.Equal(t, testBin, f.claude.added)
	require.Contains(t, readFile(t, f.desktopConfig()), `"serve"`)
}

func TestRunHTTPFirstTime(t *testing.T) {
	f := firstRunFixture(t)
	f.swVers = macOS27

	require.NoError(t, f.run())
	out := f.out.String()
	golden(t, f, "http-first-run-27.3.golden", out)

	require.Contains(t, f.claude.calls, testClaude+" mcp add-json --scope user whatsapp "+testAddJSON)
	require.Equal(t, testAddJSON, f.claude.addedJSON)
	for _, config := range []string{f.desktopConfig(), f.cursorConfig()} {
		require.JSONEq(t, `{"mcpServers": {"whatsapp": {"command": "`+testBin+`", "args": ["connect"]}}}`, readFile(t, config))
	}

	tok, err := localhttp.ReadToken(f.opts.StateDir)
	require.NoError(t, err, "the token exists before any client needs it, so `headers` works before the server first starts")
	require.NotContains(t, out, tok, "the token is never printed")
	require.Equal(t, "launcher", readFile(t, f.serverLauncher()))
	require.True(t, f.launchctlRan("kickstart", "-k", serverTarget()))

	grant := "Give the server launcher Full Disk Access and System & App Protection Override"
	require.Contains(t, out, grant)
	require.Contains(t, out, f.serverLauncher())
	restart := "launchctl kickstart -k " + serverTarget()
	require.Contains(t, out, restart)
	require.Less(t, strings.Index(out, grant), strings.Index(out, restart), "grant first, then restart the server")
	require.NotContains(t, out, "Give Claude", "the client apps need no permission")
	require.NotContains(t, out, "Give Cursor")
	require.NotContains(t, out, "Give your terminal app", "Claude Code no longer runs whatsapp-mcp from the terminal")
	require.NotContains(t, out, "Accessibility", "macOS 27.3 calls it System & App Protection Override")
	require.NotContains(t, out, "no longer need", "nothing was set up for stdio before")
}

func TestRunHTTPPermissionNameByMacOSVersion(t *testing.T) {
	const sapo, ax = "System & App Protection Override", "Accessibility"
	for _, tc := range []struct {
		version   string
		err       error
		want      []string
		forbidden string
	}{
		{version: macOS27, want: []string{sapo}, forbidden: ax},
		{version: "27.3.1", want: []string{sapo}, forbidden: ax},
		{version: "28.0", want: []string{sapo}, forbidden: ax},
		{version: "26.4", want: []string{ax}, forbidden: sapo},
		{version: "27.2.9", want: []string{ax}, forbidden: sapo},
		{err: errors.New("exit status 1"), want: []string{sapo, ax}},
		{version: "garbled", want: []string{sapo, ax}},
	} {
		t.Run(fmt.Sprint(tc.version, tc.err), func(t *testing.T) {
			f := newFixture(t)
			f.opts.SkipModel, f.opts.SkipBackup = true, true
			f.opts.Clients = []string{ClaudeDesktop}
			f.swVers, f.swVersErr = tc.version, tc.err

			require.NoError(t, f.run())
			out := f.out.String()
			require.Contains(t, out, "Give the server launcher Full Disk Access and ")
			for _, w := range tc.want {
				require.Contains(t, out, w)
			}
			if tc.forbidden != "" {
				require.NotContains(t, out, tc.forbidden)
			}
		})
	}
}

// TestRunStdioNamesThePermissionByMacOSVersion: the client and terminal steps that --stdio prints name
// the drafting permission as this macOS does (issue #159).
func TestRunStdioNamesThePermissionByMacOSVersion(t *testing.T) {
	f := firstRunFixture(t)
	f.opts.Stdio = true
	f.swVers = macOS27

	require.NoError(t, f.run())
	out := f.out.String()
	require.Contains(t, out, "Give your terminal app System & App Protection Override:")
	require.Contains(t, out, "Give Claude Full Disk Access and System & App Protection Override")
	require.Contains(t, out, "check that it has Full Disk Access and System & App Protection Override")
	require.NotContains(t, out, "Accessibility")
}

// TestRunHTTPSwitchesStdioUsers is a user of an earlier release rerunning setup: each client's stdio
// entry is switched, and the permissions those apps were given for it are named as removable.
func TestRunHTTPSwitchesStdioUsers(t *testing.T) {
	f := firstRunFixture(t)
	f.opts.Stdio = true
	require.NoError(t, f.run())
	require.NoError(t, os.WriteFile(f.cursorConfig(),
		[]byte(`{"mcpServers": {"whatsapp": {"command": "`+testBin+`", "args": ["connect"]}}}`), 0o600))

	f.opts.Stdio = false
	f.launchd = nil
	require.NoError(t, f.run())
	out := f.out.String()
	golden(t, f, "http-switch-26.4.golden", out)

	require.Contains(t, out, "Claude Code: "+string(pkgsetup.Switched))
	require.Contains(t, out, "Claude Desktop: "+string(pkgsetup.Switched))
	require.Contains(t, out, "Cursor: unchanged", "its entry already ran connect")
	require.Equal(t, testAddJSON, f.claude.addedJSON)
	require.Empty(t, f.claude.added, "the stdio entry was removed")
	require.Contains(t, readFile(t, f.desktopConfig()), `"connect"`)

	stale := "Your terminal app and Claude no longer need Full Disk Access or Accessibility for whatsapp-mcp"
	require.Contains(t, out, stale)
	require.Equal(t, 1, strings.Count(out, "no longer need"), "one line")
}

func TestRunHTTPSecondRunChangesNothing(t *testing.T) {
	f := firstRunFixture(t)
	require.NoError(t, f.run())
	before := snapshot(t, f.env.Home)
	calls := len(f.claude.calls)

	require.NoError(t, f.run())
	out := f.out.String()
	require.Equal(t, before, snapshot(t, f.env.Home))
	require.Equal(t, []string{testClaude + " mcp get whatsapp"}, f.claude.calls[calls:])
	require.Contains(t, out, "Claude Code: unchanged")
	require.Contains(t, out, "Claude Desktop: unchanged")
	require.Contains(t, out, "Cursor: unchanged")
	require.Contains(t, out, "Kept the existing server launcher")
	require.NotContains(t, out, "Give ", "the kept launchers keep their grants")
	require.NotContains(t, out, "Quit")
	require.True(t, f.launchctlRan("kickstart", "-k", serverTarget()), "a rerun restarts the server, as after brew upgrade")
}

func TestRunHTTPReplacesABadToken(t *testing.T) {
	f := newFixture(t)
	f.opts.SkipModel, f.opts.SkipBackup, f.opts.SkipClients = true, true, true
	require.NoError(t, os.MkdirAll(f.opts.StateDir, 0o700))
	path := localhttp.TokenPath(f.opts.StateDir)
	require.NoError(t, os.WriteFile(path, []byte("not a token"), 0o600))

	require.NoError(t, f.run())
	require.Contains(t, f.out.String(), "Replaced the token at "+path+", which does not hold a whatsapp-mcp token")
	_, err := localhttp.ReadToken(f.opts.StateDir)
	require.NoError(t, err)
}

func TestRunHTTPReportsATokenItCannotReplace(t *testing.T) {
	f := newFixture(t)
	f.opts.SkipModel, f.opts.SkipBackup = true, true
	f.opts.Clients = []string{Cursor}
	require.NoError(t, os.MkdirAll(localhttp.TokenPath(f.opts.StateDir), 0o700))

	require.ErrorContains(t, f.run(), "1 step failed")
	out := f.out.String()
	require.Contains(t, out, "Token: failed")
	require.Contains(t, out, "not a regular file")
	require.FileExists(t, f.cursorConfig(), "later steps still run")
}

// TestRunHTTPKickstartFailureStillListsGrants: InstallServerAgent copied the launcher but could not
// restart the server. The launcher still needs its permissions, and the error says how to restart.
func TestRunHTTPKickstartFailureStillListsGrants(t *testing.T) {
	f := newFixture(t)
	f.opts.SkipModel, f.opts.SkipBackup, f.opts.SkipClients = true, true, true
	f.env.Launchctl = func(args ...string) error {
		f.launchd = append(f.launchd, args)
		if args[0] == "kickstart" {
			return errors.New("launchctl kickstart: Operation not permitted")
		}
		return nil
	}

	require.ErrorContains(t, f.run(), "1 step failed")
	out := f.out.String()
	require.Contains(t, out, "Server: failed: the server job is installed but restarting it failed")
	require.Contains(t, out, "Give the server launcher Full Disk Access")
	require.Contains(t, out, "launchctl kickstart -k "+serverTarget())
}

func TestRunHTTPWithoutLauncherSource(t *testing.T) {
	f := newFixture(t)
	f.opts.SkipModel, f.opts.SkipBackup = true, true
	f.opts.Clients = []string{Cursor}
	f.env.Launcher = ""

	require.ErrorContains(t, f.run(), "1 step failed")
	out := f.out.String()
	require.Contains(t, out, "Server: failed")
	require.Contains(t, out, "--stdio")
	require.Empty(t, f.launchd)
	require.FileExists(t, f.cursorConfig())
}

func TestRunHTTPExistingClaudeCodeEntryIsReplaced(t *testing.T) {
	f := newFixture(t)
	f.opts.SkipModel, f.opts.SkipBackup = true, true
	f.opts.Clients = []string{ClaudeCode}
	f.claude.added = "/old/whatsapp-mcp"

	require.NoError(t, f.run())
	require.Equal(t, []string{
		testClaude + " mcp get whatsapp",
		testClaude + " mcp remove -s user whatsapp",
		testClaude + " mcp add-json --scope user whatsapp " + testAddJSON,
	}, f.claude.calls)
	var cfg map[string]string
	require.NoError(t, json.Unmarshal([]byte(f.claude.addedJSON), &cfg))
	require.Equal(t, map[string]string{"type": "http", "url": "http://127.0.0.1:47613/mcp",
		"headersHelper": "'" + testBin + "' headers"}, cfg)
	require.Contains(t, f.out.String(), "Your terminal app no longer needs")
}
