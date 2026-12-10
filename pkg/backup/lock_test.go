package backup

import (
	"errors"
	"path/filepath"
	"testing"
)

// flock locks belong to the open file, so a second Lock in the same process is refused like one from
// another process, and unlock must release the lock for the next run.
func TestLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backup.sqlite")
	unlock, err := Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(path); !errors.Is(err, ErrRunning) {
		t.Fatalf("second Lock = %v, want ErrRunning", err)
	}
	unlock()
	unlock, err = Lock(path)
	if err != nil {
		t.Fatalf("Lock after unlock = %v", err)
	}
	unlock()
}
