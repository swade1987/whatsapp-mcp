package backup

import (
	"context"
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func mode(t *testing.T, p string) os.FileMode {
	t.Helper()
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

func TestOpenCreatesPrivateFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	path := filepath.Join(dir, "backup.sqlite")
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if m := mode(t, dir); m != 0o700 {
		t.Errorf("dir mode = %o", m)
	}
	if m := mode(t, path); m != 0o600 {
		t.Errorf("file mode = %o", m)
	}
}

func TestOpenTightensExistingFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "backup.sqlite")
	if err := os.WriteFile(path, nil, 0o644); err != nil { //nolint:gosec // deliberately loose, to prove Open tightens it
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if m := mode(t, dir); m != 0o700 {
		t.Errorf("dir mode = %o", m)
	}
	if m := mode(t, path); m != 0o600 {
		t.Errorf("file mode = %o", m)
	}
}

func TestOpenIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backup.sqlite")
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	b, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	var v int
	if err := b.row(t, `PRAGMA user_version`).Scan(&v); err != nil || v != 1 {
		t.Fatalf("user_version = %d, err %v", v, err)
	}
	for _, tbl := range []string{"chats", "messages", "message_text_history", "backup_runs"} {
		var n int
		if err := b.row(t, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?`, tbl).Scan(&n); err != nil || n != 1 {
			t.Errorf("table %s missing (n=%d, err=%v)", tbl, n, err)
		}
	}
}

func openTemp(t *testing.T) *Backup {
	t.Helper()
	b, err := Open(filepath.Join(t.TempDir(), "backup.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	return b
}

func insertMinimal(t *testing.T, b *Backup, text any) {
	t.Helper()
	if _, err := b.exec(`INSERT INTO chats (chat_id, jid, type, archived, first_seen_at, updated_at) 
		VALUES (1,'j','individual',0,'T0','T0')`); err != nil {
		t.Fatal(err)
	}
	if _, err := b.exec(`INSERT INTO messages (message_id, chat_id, from_me, message_type, kind, text, first_seen_at, updated_at)
		VALUES (10,1,0,0,'text',?,'T0','T0')`, text); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteIsRefused(t *testing.T) {
	b := openTemp(t)
	insertMinimal(t, b, "a")
	for _, tbl := range []string{"messages", "chats"} {
		_, err := b.exec(`DELETE FROM ` + tbl)
		if err == nil || !strings.Contains(err.Error(), "never deleted") {
			t.Errorf("delete from %s: err = %v", tbl, err)
		}
		var n int
		if err := b.row(t, `SELECT count(*) FROM `+tbl).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s rows = %d, err %v", tbl, n, err)
		}
	}
}

func TestTextChangeIsKeptInHistory(t *testing.T) {
	b := openTemp(t)
	insertMinimal(t, b, "a")
	if _, err := b.exec(`UPDATE messages SET text='b', updated_at='T' WHERE message_id=10`); err != nil {
		t.Fatal(err)
	}
	var id int
	var text, at string
	if err := b.row(t, `SELECT message_id, text, replaced_at FROM message_text_history`).Scan(&id, &text, &at); err != nil {
		t.Fatal(err)
	}
	if id != 10 || text != "a" || at != "T" {
		t.Errorf("history = %d %q %q", id, text, at)
	}

	if _, err := b.exec(`INSERT INTO messages (message_id, chat_id, from_me, message_type, kind, text, first_seen_at, updated_at)
		VALUES (11,1,0,0,'text',NULL,'T0','T0')`); err != nil {
		t.Fatal(err)
	}
	if _, err := b.exec(`UPDATE messages SET text='x', updated_at='T2' WHERE message_id=11`); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := b.row(t, `SELECT count(*) FROM message_text_history`).Scan(&n); err != nil || n != 1 {
		t.Errorf("history rows = %d, err %v", n, err)
	}
}

func (b *Backup) exec(q string, args ...any) (sql.Result, error) {
	return b.DB().ExecContext(context.Background(), q, args...)
}

func (b *Backup) row(_ *testing.T, q string, args ...any) *sql.Row {
	return b.DB().QueryRowContext(context.Background(), q, args...)
}

// readOnlyCount opens path the way docs/backup.md tells a reader to (mode=ro) and counts chats. The pure-Go
// driver quietly recreates -wal/-shm for a read-only reader, so it cannot see the failure on its own: the file
// must be in rollback-journal mode, and the sqlite3 CLI (which refuses a WAL file without them) must read it first.
func readOnlyCount(t *testing.T, path string) int {
	t.Helper()
	if cli, err := exec.LookPath("sqlite3"); err == nil {
		out, err := exec.CommandContext(context.Background(), cli, "-readonly", "file:"+path+"?mode=ro", "SELECT count(*) FROM chats").
			CombinedOutput()
		if err != nil {
			t.Errorf("sqlite3 -readonly: %v: %s", err, out)
		}
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var jm string
	if err := db.QueryRowContext(context.Background(), `PRAGMA journal_mode`).Scan(&jm); err != nil {
		t.Fatal(err)
	}
	if jm != "delete" {
		t.Errorf("journal_mode = %q, want delete", jm)
	}
	var n int
	if err := db.QueryRowContext(context.Background(), `SELECT count(*) FROM chats`).Scan(&n); err != nil {
		t.Fatalf("read-only query after Close: %v", err)
	}
	return n
}

func TestClosedBackupOpensReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backup.sqlite")
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	insertMinimal(t, b, "a")
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if n := readOnlyCount(t, path); n != 1 {
		t.Errorf("chats = %d", n)
	}
}

func TestOpenConvertsWALBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backup.sqlite")
	old, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.ExecContext(context.Background(), `CREATE TABLE legacy (x)`); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if n := readOnlyCount(t, path); n != 0 {
		t.Errorf("chats = %d", n)
	}
}
