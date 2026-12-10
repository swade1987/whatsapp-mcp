package backup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// SnapshotPath is the snapshot written beside the backup at path: backup.sqlite gives
// backup-snapshot.sqlite.
func SnapshotPath(path string) string {
	ext := filepath.Ext(path)
	return strings.TrimSuffix(path, ext) + "-snapshot" + ext
}

// snapshotTemp is where Snapshot writes before renaming. Its leading dot keeps it out of most
// file listings, and off-site backup tools should skip it.
func snapshotTemp(snapshot string) string {
	return filepath.Join(filepath.Dir(snapshot), "."+filepath.Base(snapshot)+".tmp")
}

// Snapshot replaces SnapshotPath(the backup) with a consistent copy of the backup, for backup tools
// that copy files on a schedule and could otherwise catch the backup mid-write. VACUUM INTO reads
// the backup in one transaction, into a temporary file that is synced and then renamed over the old
// snapshot, so the snapshot is always one complete copy. Call it while holding the backup lock:
// the temporary file has a fixed name, and one left by a killed run is removed first.
func (b *Backup) Snapshot(ctx context.Context) (err error) {
	snap := SnapshotPath(b.path)
	tmp := snapshotTemp(snap)
	if err := os.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove old snapshot temporary file: %w", err)
	}
	// VACUUM INTO accepts an empty file; creating it first makes it private, as SQLite would use the umask.
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create snapshot: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("create snapshot: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmp)
		}
	}()
	if _, err := b.db.ExecContext(ctx, `VACUUM INTO ?`, tmp); err != nil {
		return fmt.Errorf("write snapshot: %w", err)
	}
	// VACUUM INTO does not sync its output; sync before the rename so a crash cannot leave a renamed,
	// half-written snapshot.
	if f, err = os.OpenFile(tmp, os.O_RDWR, 0); err != nil {
		return fmt.Errorf("sync snapshot: %w", err)
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return fmt.Errorf("sync snapshot: %w", err)
	}
	if err := os.Rename(tmp, snap); err != nil {
		return fmt.Errorf("replace snapshot: %w", err)
	}
	return nil
}
