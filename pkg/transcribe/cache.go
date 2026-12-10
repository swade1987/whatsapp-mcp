package transcribe

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"

	// Registers the "sqlite" driver.
	_ "modernc.org/sqlite"
)

const cacheSchema = `CREATE TABLE IF NOT EXISTS transcripts (
	message_id INTEGER NOT NULL,
	media_path TEXT NOT NULL,
	size       INTEGER NOT NULL,
	text       TEXT NOT NULL,
	PRIMARY KEY (message_id, media_path, size)
)`

// cacheBusyTimeout is how long a cache query waits for another process's lock (two servers can
// share the cache) before failing with SQLITE_BUSY.
const cacheBusyTimeout = "5000" // milliseconds

// openCache opens, creating if needed, the transcript cache at path with mode 0600.
func openCache(path string) (*sql.DB, error) {
	// SQLite creates the file with the umask's mode (usually 0644); create it first so it never is.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create transcript cache: %w", err)
	}
	if err := errors.Join(f.Chmod(0o600), f.Close()); err != nil {
		return nil, fmt.Errorf("make transcript cache private: %w", err)
	}
	dsn := (&url.URL{Scheme: "file", Path: path, RawQuery: "_pragma=busy_timeout(" + cacheBusyTimeout + ")"}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open transcript cache: %w", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(context.Background(), cacheSchema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("create transcript cache: %w", err)
	}
	return db, nil
}

func cacheGet(ctx context.Context, db *sql.DB, id int64, path string, size int64) (text string, found bool, err error) {
	err = db.QueryRowContext(ctx,
		`SELECT text FROM transcripts WHERE message_id = ? AND media_path = ? AND size = ?`, id, path, size).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return text, true, nil
}

func cachePut(ctx context.Context, db *sql.DB, id int64, path string, size int64, text string) error {
	_, err := db.ExecContext(ctx,
		`INSERT OR REPLACE INTO transcripts (message_id, media_path, size, text) VALUES (?, ?, ?, ?)`, id, path, size, text)
	return err
}
