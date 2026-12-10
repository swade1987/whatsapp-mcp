package setup

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	testBin    = "/opt/homebrew/bin/whatsapp-mcp"
	testClaude = "/usr/local/bin/claude"
	getLine    = testClaude + " mcp get whatsapp"
)

// recorder stands in for running a command. out and errs map a joined command line to its output and error.
type recorder struct {
	calls []string
	out   map[string]string
	errs  map[string]error
}

func (r *recorder) run(name string, args ...string) ([]byte, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	r.calls = append(r.calls, line)
	return []byte(r.out[line]), r.errs[line]
}

// foundClaude is a lookPath that finds claude at testClaude.
func foundClaude(string) (string, error) { return testClaude, nil }

// getOutput is what `claude mcp get whatsapp` prints (Claude Code 2.1.341) for a stdio server.
func getOutput(command string) string {
	return "whatsapp:\n  Scope: User config (available in all your projects)\n  Status: \u2714 Connected\n  Type: stdio\n" +
		"  Command: " + command + "\n  Args: serve\n\nTo remove this server, run: claude mcp remove whatsapp -s user\n"
}

const (
	addLine    = testClaude + " mcp add -s user whatsapp -- " + testBin + " serve"
	removeLine = testClaude + " mcp remove -s user whatsapp"
)

func TestRegisterClaudeCodeMissingCLI(t *testing.T) {
	r := &recorder{}
	lookPath := func(string) (string, error) { return "", errors.New("executable file not found in $PATH") }

	got, err := RegisterClaudeCode(r.run, lookPath, testBin)
	require.ErrorContains(t, err, "claude")
	require.Equal(t, Unchanged, got)
	require.Empty(t, r.calls)
}

func TestRegisterClaudeCodeAddsWhenAbsent(t *testing.T) {
	r := &recorder{errs: map[string]error{getLine: errors.New("exit status 1")}}

	got, err := RegisterClaudeCode(r.run, foundClaude, testBin)
	require.NoError(t, err)
	require.Equal(t, Added, got)
	require.Equal(t, []string{getLine, addLine}, r.calls)
}

func TestRegisterClaudeCodeSkipsWhenRegistered(t *testing.T) {
	r := &recorder{out: map[string]string{getLine: getOutput(testBin)}}

	got, err := RegisterClaudeCode(r.run, foundClaude, testBin)
	require.NoError(t, err)
	require.Equal(t, Unchanged, got)
	require.Equal(t, []string{getLine}, r.calls)
}

func TestRegisterClaudeCodeReplacesStaleCommand(t *testing.T) {
	r := &recorder{out: map[string]string{getLine: getOutput("/Users/someone/bin/whatsapp-mcp")}}

	got, err := RegisterClaudeCode(r.run, foundClaude, testBin)
	require.NoError(t, err)
	require.Equal(t, Updated, got)
	require.Equal(t, []string{getLine, removeLine, addLine}, r.calls)
}

func TestRegisterClaudeCodeReplacesStaleArgs(t *testing.T) {
	out := strings.Replace(getOutput(testBin), "Args: serve", "Args: serve --verbose", 1)
	r := &recorder{out: map[string]string{getLine: out}}

	got, err := RegisterClaudeCode(r.run, foundClaude, testBin)
	require.NoError(t, err)
	require.Equal(t, Updated, got)
	require.Equal(t, []string{getLine, removeLine, addLine}, r.calls)
}

func TestRegisterClaudeCodeStaleOutsideUserScope(t *testing.T) {
	r := &recorder{
		out:  map[string]string{getLine: getOutput("/old/whatsapp-mcp")},
		errs: map[string]error{removeLine: errors.New("exit status 1")},
	}

	got, err := RegisterClaudeCode(r.run, foundClaude, testBin)
	require.ErrorContains(t, err, "claude mcp remove whatsapp")
	require.ErrorContains(t, err, "/old/whatsapp-mcp")
	require.Equal(t, Unchanged, got)
	require.Equal(t, []string{getLine, removeLine}, r.calls, "nothing is added when the stale entry could not be removed")
}

func TestRegisterClaudeCodeReportsAddFailure(t *testing.T) {
	r := &recorder{errs: map[string]error{
		getLine: errors.New("exit status 1"),
		addLine: errors.New("exit status 2"),
	}}

	_, err := RegisterClaudeCode(r.run, foundClaude, testBin)
	require.ErrorContains(t, err, "exit status 2")
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(b)
}

func TestRegisterJSONClientPreservesOtherKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "claude_desktop_config.json")
	require.NoError(t, os.WriteFile(path, []byte(`{
  "globalShortcut": "Ctrl+Space",
  "mcpServers": {
    "github": {"command": "gh-mcp", "args": ["stdio"], "env": {"TOKEN": "x"}}
  }
}`), 0o600))

	got, err := RegisterJSONClient(path, testBin)
	require.NoError(t, err)
	require.Equal(t, Added, got)
	require.JSONEq(t, `{
  "globalShortcut": "Ctrl+Space",
  "mcpServers": {
    "github": {"command": "gh-mcp", "args": ["stdio"], "env": {"TOKEN": "x"}},
    "whatsapp": {"command": "`+testBin+`", "args": ["serve"]}
  }
}`, readFile(t, path))
}

func TestRegisterJSONClientIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"mcpServers": {"other": {"command": "x"}}}`), 0o600))

	got, err := RegisterJSONClient(path, testBin)
	require.NoError(t, err)
	require.Equal(t, Added, got)
	first := readFile(t, path)

	got, err = RegisterJSONClient(path, testBin)
	require.NoError(t, err)
	require.Equal(t, Unchanged, got)
	require.Equal(t, first, readFile(t, path))
}

func TestRegisterJSONClientRefusesUnparseable(t *testing.T) {
	for name, body := range map[string]string{
		"invalid JSON":          `{"mcpServers": {,}`,
		"not an object":         `["mcpServers"]`,
		"mcpServers not object": `{"mcpServers": []}`,
		"null":                  `null`,
		"trailing garbage":      `{} {}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "mcp.json")
			require.NoError(t, os.WriteFile(path, []byte(body), 0o600))

			got, err := RegisterJSONClient(path, testBin)
			require.ErrorContains(t, err, path)
			require.Equal(t, Unchanged, got)
			require.Equal(t, body, readFile(t, path))
		})
	}
}

func TestRegisterJSONClientCreatesMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".cursor", "mcp.json")

	got, err := RegisterJSONClient(path, testBin)
	require.NoError(t, err)
	require.Equal(t, Added, got)
	require.JSONEq(t, `{"mcpServers": {"whatsapp": {"command": "`+testBin+`", "args": ["serve"]}}}`, readFile(t, path))
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

func TestRegisterJSONClientTreatsEmptyFileAsEmptyConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	require.NoError(t, os.WriteFile(path, []byte("  \n"), 0o600))

	got, err := RegisterJSONClient(path, testBin)
	require.NoError(t, err)
	require.Equal(t, Added, got)
	require.JSONEq(t, `{"mcpServers": {"whatsapp": {"command": "`+testBin+`", "args": ["serve"]}}}`, readFile(t, path))
}

func TestRegisterJSONClientUpdatesStaleEntry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"mcpServers": {"whatsapp": {"command": "/old/whatsapp-mcp", "args": ["serve"]}}}`), 0o600))

	got, err := RegisterJSONClient(path, testBin)
	require.NoError(t, err)
	require.Equal(t, Updated, got)
	require.JSONEq(t, `{"mcpServers": {"whatsapp": {"command": "`+testBin+`", "args": ["serve"]}}}`, readFile(t, path))
}

func TestRegisterJSONClientKeepsModeAndSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "dotfiles-mcp.json")
	require.NoError(t, os.WriteFile(target, []byte(`{}`), 0o644)) //nolint:gosec // a readable mode the write must keep
	link := filepath.Join(dir, "mcp.json")
	require.NoError(t, os.Symlink(target, link))

	got, err := RegisterJSONClient(link, testBin)
	require.NoError(t, err)
	require.Equal(t, Added, got)

	info, err := os.Lstat(link)
	require.NoError(t, err)
	require.NotZero(t, info.Mode()&os.ModeSymlink, "the symlink must survive")
	info, err = os.Stat(target)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o644), info.Mode().Perm())
	require.Contains(t, readFile(t, target), testBin)
}

func TestRegisterClaudeCodeAddFailsAfterRemove(t *testing.T) {
	r := &recorder{
		out:  map[string]string{getLine: getOutput("/old/whatsapp-mcp")},
		errs: map[string]error{addLine: errors.New("exit status 2")},
	}

	_, err := RegisterClaudeCode(r.run, foundClaude, testBin)
	require.ErrorContains(t, err, "removed")
	require.ErrorContains(t, err, "exit status 2")
}
