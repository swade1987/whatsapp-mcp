package localhttp

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

const testToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestCheckLoopback(t *testing.T) {
	for _, ok := range []string{"127.0.0.1:47613", "127.0.0.2:1", "[::1]:8080"} {
		require.NoError(t, CheckLoopback("--http", ok), ok)
	}
	for _, bad := range []string{"0.0.0.0:47613", "[::]:1", "localhost:47613", "192.168.1.20:47613", ":47613",
		"127.0.0.1", "example.com:80", "", "127.0.0.1:0", "127.0.0.1:65536", "127.0.0.1:x"} {
		require.Error(t, CheckLoopback("--http", bad), bad)
	}
}

func TestTokenCreatedPrivateAndStable(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	tok, err := LoadOrCreateToken(dir)
	require.NoError(t, err)
	require.Len(t, tok, 64)
	info, err := os.Stat(TokenPath(dir))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	dinfo, err := os.Stat(dir)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o700), dinfo.Mode().Perm())

	again, err := LoadOrCreateToken(dir)
	require.NoError(t, err)
	require.Equal(t, tok, again)
	read, err := ReadToken(dir)
	require.NoError(t, err)
	require.Equal(t, tok, read)
}

func TestReadTokenMissing(t *testing.T) {
	_, err := ReadToken(t.TempDir())
	require.ErrorIs(t, err, fs.ErrNotExist)
}

func TestTokenRefusedWhenReadableByOthers(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(TokenPath(dir), []byte(testToken+"\n"), 0o600))
	require.NoError(t, os.Chmod(TokenPath(dir), 0o644))
	_, err := LoadOrCreateToken(dir)
	require.ErrorContains(t, err, "other users")
}

func TestTokenRefusedWhenOwnedByAnotherUser(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(TokenPath(dir), []byte(testToken+"\n"), 0o600))
	own := getuid
	t.Cleanup(func() { getuid = own })
	getuid = func() int { return own() + 1 }
	_, err := LoadOrCreateToken(dir)
	require.ErrorContains(t, err, "not owned by you")
}

// TestTokenCreatedOnceUnderRace starts many first runs at once: all must get the same token, and no
// temporary file may be left behind.
func TestTokenCreatedOnceUnderRace(t *testing.T) {
	dir := t.TempDir()
	const n = 20
	toks := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			toks[i], errs[i] = LoadOrCreateToken(dir)
		}(i)
	}
	wg.Wait()
	for i := range n {
		require.NoError(t, errs[i])
		require.Equal(t, toks[0], toks[i])
	}
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1, "only the token file remains")
}

// TestTokenIgnoresStrayTempFile is the state a process killed mid-write leaves: a temporary file and
// no token. The next run must create a token as usual.
func TestTokenIgnoresStrayTempFile(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "."+TokenFile+".123.tmp"), nil, 0o600))
	tok, err := LoadOrCreateToken(dir)
	require.NoError(t, err)
	require.Len(t, tok, 64)
}

func TestTokenRefusedWhenSymlinkOrGarbage(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "elsewhere")
	require.NoError(t, os.WriteFile(target, []byte(testToken), 0o600))
	require.NoError(t, os.Symlink(target, TokenPath(dir)))
	_, err := LoadOrCreateToken(dir)
	require.ErrorContains(t, err, "not a regular file")

	dir = t.TempDir()
	require.NoError(t, os.WriteFile(TokenPath(dir), []byte("not a token"), 0o600))
	_, err = LoadOrCreateToken(dir)
	require.ErrorContains(t, err, "does not hold")
}

func TestTokenSymlinkRefusedAtOpen(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "elsewhere")
	require.NoError(t, os.WriteFile(target, []byte(testToken), 0o600))
	require.NoError(t, os.Symlink(target, TokenPath(dir)))
	_, err := ReadToken(dir)
	require.ErrorContains(t, err, "not a regular file")
}

func TestDefaultStateDir(t *testing.T) {
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	require.Equal(t, filepath.Join(home, "Library", "Application Support", "whatsapp-mcp"), DefaultStateDir())
}
