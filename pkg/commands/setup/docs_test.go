package setup

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// docLauncher is how docs/installation.md writes the launcher path setup prints.
const docLauncher = "/Users/<you>/Library/Application Support/whatsapp-mcp/whatsapp-mcp-backup"

// TestInstallationGuideMatchesNextSteps keeps the guide's permission steps in the same words and order
// as the "What to do next" list setup prints, so a reader can follow either one. Keep the guide's
// repository path (docs/installation.md) in the ReadFile call: .github/scripts/docs-only.sh finds it
// there, so a pull request that edits the guide still runs this test.
func TestInstallationGuideMatchesNextSteps(t *testing.T) {
	data, err := os.ReadFile("../../../docs/installation.md")
	require.NoError(t, err)
	// The guide sets paths in code spans so they render as written; setup prints them bare.
	guide := strings.ReplaceAll(string(data), "`", "")

	desktop := clients[ClaudeDesktop]
	steps := []string{grant(desktop.app, desktop.app, fullDiskAccess, accessibility), launcherGrant(docLauncher), desktop.restart}
	lines := make([]string, len(steps))
	for i, s := range steps {
		lines[i] = fmt.Sprintf("%d. %s", i+1, s)
	}
	want := strings.Join(lines, "\n")
	require.True(t, strings.Contains(guide, want),
		"docs/installation.md must list these steps, as setup prints them for Claude Desktop:\n%s", want)

	cursor := clients[Cursor]
	for _, s := range []string{
		grant(cursor.app, cursor.app, fullDiskAccess, accessibility), cursor.restart,
		terminalGrantText(fullDiskAccess, accessibility), clients[ClaudeCode].restart,
	} {
		require.True(t, strings.Contains(guide, s), "docs/installation.md must quote this step as setup prints it:\n%s", s)
	}
}

// TestRestartStepsSayClosingTheWindowIsNotEnough checks every app that must be quit says so.
func TestRestartStepsSayClosingTheWindowIsNotEnough(t *testing.T) {
	for _, id := range []string{ClaudeDesktop, Cursor} {
		require.Contains(t, clients[id].restart, "not just closing the window", id)
	}
}
