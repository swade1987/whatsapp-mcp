// Package store reads WhatsApp desktop's databases, read-only.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	// Registers the "sqlite" driver.
	_ "modernc.org/sqlite"
)

// appleEpochOffset converts Core Data timestamps (seconds since 2001-01-01) to Unix time.
const appleEpochOffset = 978307200

var (
	// ErrNotFound is returned when a chat does not exist.
	ErrNotFound = errors.New("chat not found")
	// ErrNoPhone is returned when no phone number can be resolved for a chat.
	ErrNoPhone = errors.New("no phone number for chat")
	// ErrUnreadableDraft is returned when a chat has a saved draft whose text cannot be extracted.
	ErrUnreadableDraft = errors.New("saved draft exists but its text is unreadable")
)

// Store gives read-only access to WhatsApp's chat and contacts databases.
type Store struct {
	dir      string
	chat     *sql.DB
	contacts *sql.DB
}

// DefaultContainerDir returns WhatsApp's shared group container directory.
func DefaultContainerDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Group Containers", "group.net.whatsapp.WhatsApp.shared")
}

// Open opens ChatStorage.sqlite and ContactsV2.sqlite in containerDir with mode=ro.
func Open(containerDir string) (*Store, error) {
	chat, err := openRO(filepath.Join(containerDir, "ChatStorage.sqlite"))
	if err != nil {
		return nil, err
	}
	contacts, err := openRO(filepath.Join(containerDir, "ContactsV2.sqlite"))
	if err != nil {
		_ = chat.Close()
		return nil, err
	}
	return &Store{dir: containerDir, chat: chat, contacts: contacts}, nil
}

func openRO(path string) (*sql.DB, error) {
	// Open, not Stat: macOS privacy protection (no Full Disk Access) refuses the open with EPERM, and this
	// error, unlike SQLite's "unable to open", carries fs.ErrPermission for the caller to explain.
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("whatsapp database: %w", err)
	}
	_ = f.Close()
	dsn := (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=busy_timeout(5000)"}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if err := db.PingContext(context.Background()); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return db, nil
}

// Close closes both databases.
func (s *Store) Close() error {
	return errors.Join(s.chat.Close(), s.contacts.Close())
}
