package setup

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// backupFixture is a fake home and state dir plus a launcher binary to install.
type backupFixture struct {
	home, state, src string
	calls            [][]string
	errs             map[string]error // keyed by launchctl subcommand
}

func newBackupFixture(t *testing.T) *backupFixture {
	t.Helper()
	dir := t.TempDir()
	f := &backupFixture{home: filepath.Join(dir, "home"), state: filepath.Join(dir, "home", "state"), src: filepath.Join(dir, "launcher-src")}
	require.NoError(t, os.WriteFile(f.src, []byte("new launcher"), 0o600))
	return f
}

func (f *backupFixture) launchctl(args ...string) error {
	f.calls = append(f.calls, args)
	return f.errs[args[0]]
}

func (f *backupFixture) install() (launcher string, installed bool, err error) {
	return InstallBackupAgent(f.state, f.src, f.home, f.launchctl)
}

func (f *backupFixture) plistPath() string {
	return filepath.Join(f.home, "Library", "LaunchAgents", "com.swade1987.whatsapp-mcp.backup.plist")
}

func TestInstallBackupAgentKeepsExistingLauncher(t *testing.T) {
	f := newBackupFixture(t)
	launcher := filepath.Join(f.state, "whatsapp-mcp-backup")
	require.NoError(t, os.MkdirAll(f.state, 0o700))
	require.NoError(t, os.WriteFile(launcher, []byte("granted launcher"), 0o600))

	path, installed, err := f.install()
	require.NoError(t, err)
	require.False(t, installed)
	require.Equal(t, launcher, path)
	got, err := os.ReadFile(launcher)
	require.NoError(t, err)
	require.Equal(t, "granted launcher", string(got))
}

func TestInstallBackupAgentCopiesLauncherWhenAbsent(t *testing.T) {
	f := newBackupFixture(t)
	require.NoError(t, os.MkdirAll(f.state, 0o755))
	require.NoError(t, os.Chmod(f.state, 0o755))

	path, installed, err := f.install()
	require.NoError(t, err)
	require.True(t, installed)
	require.Equal(t, filepath.Join(f.state, "whatsapp-mcp-backup"), path)
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "new launcher", string(got))
	requireMode(t, path, 0o700)
	requireMode(t, f.state, 0o700)
	entries, err := os.ReadDir(f.state)
	require.NoError(t, err)
	require.Len(t, entries, 1, "no temporary files are left beside the launcher")
}

func TestInstallBackupAgentMissingSourceInstallsNothing(t *testing.T) {
	f := newBackupFixture(t)
	f.src = filepath.Join(t.TempDir(), "absent")

	_, _, err := f.install()
	require.ErrorContains(t, err, f.src)
	require.NoFileExists(t, filepath.Join(f.state, "whatsapp-mcp-backup"))
	require.NoFileExists(t, f.plistPath())
	require.Empty(t, f.calls)
}

// plist mirrors the parts of the launchd job the tests check.
type plist struct {
	Keys    []string `xml:"dict>key"`
	Strings []string `xml:"dict>string"`
	Program []string `xml:"dict>array>string"`
}

func TestInstallBackupAgentRendersPlist(t *testing.T) {
	f := newBackupFixture(t)
	f.home = filepath.Join(t.TempDir(), "R&D <home>") // characters that must be escaped in XML
	f.state = filepath.Join(f.home, "state")

	_, _, err := f.install()
	require.NoError(t, err)
	data, err := os.ReadFile(f.plistPath())
	require.NoError(t, err)
	require.NotContains(t, string(data), "@")

	var p plist
	require.NoError(t, xml.Unmarshal(data, &p), string(data))
	require.Equal(t, []string{filepath.Join(f.state, "whatsapp-mcp-backup")}, p.Program)
	require.Contains(t, p.Strings, "com.swade1987.whatsapp-mcp.backup")
	require.Contains(t, p.Strings, f.home)
	require.Contains(t, p.Strings, filepath.Join(f.state, "backup.log"))
	requireMode(t, f.plistPath(), 0o644)
}

func TestInstallBackupAgentReloads(t *testing.T) {
	f := newBackupFixture(t)
	f.errs = map[string]error{"bootout": errors.New("not loaded")} // the first install has nothing to unload

	_, _, err := f.install()
	require.NoError(t, err)
	domain := fmt.Sprintf("gui/%d", os.Getuid())
	require.Equal(t, [][]string{
		{"bootout", domain + "/com.swade1987.whatsapp-mcp.backup"},
		{"bootstrap", domain, f.plistPath()},
	}, f.calls)
}

func TestInstallBackupAgentReportsBootstrapFailure(t *testing.T) {
	f := newBackupFixture(t)
	f.errs = map[string]error{"bootstrap": errors.New("Bootstrap failed: 5: Input/output error")}

	_, _, err := f.install()
	require.ErrorContains(t, err, "Input/output error")
	require.True(t, strings.Contains(err.Error(), "launchctl bootstrap"), err.Error())
}
