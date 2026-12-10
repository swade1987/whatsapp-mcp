package setup

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// fakeGet writes body to w and then returns err, standing in for a download.
func fakeGet(calls *int, body string, err error) func(context.Context, string, io.Writer) error {
	return func(_ context.Context, _ string, w io.Writer) error {
		*calls++
		if _, werr := io.WriteString(w, body); werr != nil {
			return werr
		}
		return err
	}
}

func requireMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, want, info.Mode().Perm(), path)
}

func TestEnsureModelCreatesPrivateDirs(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state")
	models := filepath.Join(state, "models")
	require.NoError(t, os.MkdirAll(models, 0o755))
	require.NoError(t, os.Chmod(state, 0o755))
	require.NoError(t, os.Chmod(models, 0o755))

	calls := 0
	path, downloaded, err := EnsureModel(context.Background(), state, "https://example.invalid/m.bin", fakeGet(&calls, "model", nil))
	require.NoError(t, err)
	require.True(t, downloaded)
	require.Equal(t, 1, calls)
	require.Equal(t, filepath.Join(models, "ggml-large-v3-turbo.bin"), path)
	requireMode(t, state, 0o700)
	requireMode(t, models, 0o700)
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "model", string(got))
}

func TestEnsureModelSkipsWhenPresent(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state")
	existing := filepath.Join(state, "models", "ggml-large-v3-turbo.bin")
	require.NoError(t, os.MkdirAll(filepath.Dir(existing), 0o700))
	require.NoError(t, os.WriteFile(existing, []byte("old"), 0o600))

	calls := 0
	path, downloaded, err := EnsureModel(context.Background(), state, "https://example.invalid/m.bin", fakeGet(&calls, "new", nil))
	require.NoError(t, err)
	require.False(t, downloaded)
	require.Zero(t, calls)
	require.Equal(t, existing, path)
	got, err := os.ReadFile(existing)
	require.NoError(t, err)
	require.Equal(t, "old", string(got))
}

func TestEnsureModelLeavesNoPartialOnFailure(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state")
	boom := errors.New("connection reset")

	calls := 0
	path, downloaded, err := EnsureModel(context.Background(), state, "https://example.invalid/m.bin", fakeGet(&calls, "half a mod", boom))
	require.ErrorIs(t, err, boom)
	require.False(t, downloaded)
	require.Empty(t, path)
	model := filepath.Join(state, "models", "ggml-large-v3-turbo.bin")
	require.NoFileExists(t, model)
	require.NoFileExists(t, model+".part")
}
