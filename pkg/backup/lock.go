package backup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// ErrRunning means another backup holds the lock on the same backup file.
var ErrRunning = errors.New("another backup is running")

// LockPath is the lock file for the backup at path.
func LockPath(path string) string { return path + ".lock" }

// Lock takes an exclusive flock on the lock file beside the backup at path, without waiting, and
// returns the function that releases it. Hold it for the whole run: with only one backup at a time,
// a run that takes the lock knows any backup_runs row still marked running belongs to a backup that
// was killed. If another backup holds the lock, the error wraps ErrRunning. The kernel releases the
// lock when the process exits, however it exits.
func Lock(path string) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create backup directory: %w", err)
	}
	f, err := os.OpenFile(LockPath(path), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open the backup lock: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("%w (it holds %s), so this run did nothing", ErrRunning, LockPath(path))
		}
		return nil, fmt.Errorf("take the backup lock: %w", err)
	}
	return func() { _ = f.Close() }, nil
}
