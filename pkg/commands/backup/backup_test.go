package backup

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/swade1987/whatsapp-mcp/pkg/backup"
	"github.com/swade1987/whatsapp-mcp/pkg/common"
	"github.com/swade1987/whatsapp-mcp/pkg/store/storetest"
)

func TestBackupAgainstFixture(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state")
	rep, err := Backup(context.Background(), Config{ContainerDir: storetest.Build(t), StateDir: state})
	require.NoError(t, err)
	assert.Equal(t, 12, rep.MessagesInSource)

	info, err := os.Stat(filepath.Join(state, "backup.sqlite"))
	require.NoError(t, err)
	assert.Equal(t, fs.FileMode(0o600), info.Mode().Perm())
}

func TestBackupSurvivesTranscriberFailure(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state")
	// A directory where the transcript cache file belongs makes transcribe.New fail.
	require.NoError(t, os.MkdirAll(filepath.Join(state, "transcripts.sqlite"), 0o700))
	file := filepath.Join(t.TempDir(), "elsewhere", "backup.sqlite")

	rep, err := Backup(context.Background(), Config{
		ContainerDir: storetest.Build(t), StateDir: state, BackupFile: file, MaxTranscriptions: 5,
	})
	require.NoError(t, err)
	assert.Equal(t, 12, rep.MessagesInSource)
}

func TestBackupPermissionErrorIsLoud(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	container := storetest.Build(t)
	require.NoError(t, os.Chmod(container, 0o000))
	t.Cleanup(func() { _ = os.Chmod(container, 0o700) })
	state := filepath.Join(t.TempDir(), "state")

	_, err := Backup(context.Background(), Config{ContainerDir: container, StateDir: state})
	require.Error(t, err)
	assert.True(t, errors.Is(err, fs.ErrPermission), err.Error())
	assert.Contains(t, err.Error(), "Full Disk Access")
	assert.Contains(t, err.Error(), LauncherPath(state))

	b, err := backup.Open(filepath.Join(state, "backup.sqlite"))
	require.NoError(t, err)
	defer func() { _ = b.Close() }()
	var n int
	var msg string
	require.NoError(t, b.DB().QueryRow(`SELECT COUNT(*), COALESCE(MAX(error), '') FROM backup_runs WHERE status = 'failed'`).Scan(&n, &msg))
	assert.Equal(t, 1, n)
	assert.Contains(t, msg, "Full Disk Access")
}

func TestBackupCommandRegistered(t *testing.T) {
	for _, c := range common.GetCommands() {
		if c.Name != "backup" {
			continue
		}
		names := map[string]bool{}
		for _, f := range c.Flags {
			names[f.Names()[0]] = true
		}
		for _, want := range []string{"container-dir", "state-dir", "backup-file", "max-transcriptions"} {
			assert.True(t, names[want], want)
		}
		return
	}
	t.Fatal("backup command not registered")
}
