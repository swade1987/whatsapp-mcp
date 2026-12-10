package backup

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/swade1987/whatsapp-mcp/pkg/store/storetest"
)

func TestSnapshotPath(t *testing.T) {
	for in, want := range map[string]string{
		"/s/backup.sqlite": "/s/backup-snapshot.sqlite",
		"/s/chats.db":      "/s/chats-snapshot.db",
		"/s/backup":        "/s/backup-snapshot",
	} {
		if got := SnapshotPath(in); got != want {
			t.Errorf("SnapshotPath(%q) = %q, want %q", in, got, want)
		}
	}
}

// The snapshot is a private, complete, readable copy that each call replaces, and a temporary file
// left by a run that was killed mid-snapshot does not stop the next one.
func TestSnapshot(t *testing.T) {
	b := openTemp(t)
	dir := storetest.Build(t)
	runOnce(t, b, dir, nil)
	snap := SnapshotPath(b.path)
	tmp := snapshotTemp(snap)
	if err := os.WriteFile(tmp, []byte("left by a killed run"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := b.Snapshot(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := mode(t, snap); got != 0o600 {
		t.Errorf("snapshot mode = %v, want 0600", got)
	}
	if got, want := readOnlyCount(t, snap), b.count(t, `SELECT count(*) FROM chats`); got != want || got == 0 {
		t.Errorf("snapshot has %d chats, backup has %d", got, want)
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Errorf("temporary file %s still there: %v", tmp, err)
	}

	if _, err := b.exec(`INSERT INTO chats (chat_id, jid, type, archived, first_seen_at, updated_at)
		VALUES (999, 'x@s.whatsapp.net', 'direct', 0, '', '')`); err != nil {
		t.Fatal(err)
	}
	if err := b.Snapshot(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, want := readOnlyCount(t, snap), b.count(t, `SELECT count(*) FROM chats`); got != want {
		t.Errorf("after a second snapshot it has %d chats, backup has %d", got, want)
	}
	entries, err := os.ReadDir(filepath.Dir(snap))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "backup.sqlite" && e.Name() != "backup.sqlite.lock" && e.Name() != filepath.Base(snap) {
			t.Errorf("unexpected file %s beside the backup", e.Name())
		}
	}
}
