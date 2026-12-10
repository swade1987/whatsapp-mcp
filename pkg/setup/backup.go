package setup

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/swade1987/whatsapp-mcp/launchd"
)

const (
	// BackupAgentLabel is the launchd label of the hourly backup job.
	BackupAgentLabel = "com.swade1987.whatsapp-mcp.backup"
	launcherFile     = "whatsapp-mcp-backup"
)

// InstallBackupAgent installs the hourly backup job and returns the launcher's path. installed
// reports whether the launcher was copied in this call, in which case it needs Full Disk Access.
//
// macOS ties the Full Disk Access grant to the launcher file, so a launcher already at
// <stateDir>/whatsapp-mcp-backup is never replaced; launcherSrc is copied there only if it is absent.
// The copy goes through a temporary file, so an interrupted copy never leaves a broken launcher that
// later runs would keep. The job definition is rendered from launchd.BackupPlist, checked to be
// well-formed XML before it is written to ~/Library/LaunchAgents, and then reloaded with
// `launchctl bootout` (whose failure only means the job was not loaded) and `launchctl bootstrap`.
func InstallBackupAgent(
	stateDir, launcherSrc, home string, launchctl func(args ...string) error,
) (launcher string, installed bool, err error) {
	// MkdirAll leaves an existing directory's mode alone, so tighten it explicitly.
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return "", false, fmt.Errorf("create %s: %w", stateDir, err)
	}
	if err := os.Chmod(stateDir, 0o700); err != nil {
		return "", false, fmt.Errorf("make %s private: %w", stateDir, err)
	}
	launcher = filepath.Join(stateDir, launcherFile)
	if _, err := os.Lstat(launcher); errors.Is(err, os.ErrNotExist) {
		if err := copyLauncher(launcherSrc, launcher); err != nil {
			return "", false, err
		}
		installed = true
	} else if err != nil {
		return "", false, fmt.Errorf("check for launcher: %w", err)
	}

	plist, err := renderBackupPlist(launcher, home, filepath.Join(stateDir, "backup.log"))
	if err != nil {
		return "", false, err
	}
	agents := filepath.Join(home, "Library", "LaunchAgents")
	if err := os.MkdirAll(agents, 0o755); err != nil {
		return "", false, fmt.Errorf("create %s: %w", agents, err)
	}
	plistPath := filepath.Join(agents, BackupAgentLabel+".plist")
	if err := replaceFile(plistPath, bytes.NewReader(plist), 0o644); err != nil {
		return "", false, fmt.Errorf("write %s: %w", plistPath, err)
	}

	domain := fmt.Sprintf("gui/%d", os.Getuid())
	_ = launchctl("bootout", domain+"/"+BackupAgentLabel) // fails when the job is not loaded, which is fine
	if err := launchctl("bootstrap", domain, plistPath); err != nil {
		return "", false, fmt.Errorf("launchctl bootstrap %s: %w", plistPath, err)
	}
	return launcher, installed, nil
}

// copyLauncher copies src to dst (mode 0700) through a temporary file in dst's directory.
func copyLauncher(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("open launcher %s: %w", src, err)
	}
	defer func() { _ = in.Close() }()
	if err := replaceFile(dst, in, 0o700); err != nil {
		return fmt.Errorf("install launcher %s: %w", dst, err)
	}
	return nil
}

// renderBackupPlist fills in the job template, escaping each value for XML, and checks the result parses.
func renderBackupPlist(launcher, home, logPath string) ([]byte, error) {
	esc := func(s string) string {
		var b strings.Builder
		_ = xml.EscapeText(&b, []byte(s)) // writing to a strings.Builder cannot fail
		return b.String()
	}
	out := []byte(strings.NewReplacer(
		"@LAUNCHER@", esc(launcher), "@HOME@", esc(home), "@LOG@", esc(logPath),
	).Replace(launchd.BackupPlist))
	dec := xml.NewDecoder(bytes.NewReader(out))
	for {
		if _, err := dec.Token(); errors.Is(err, io.EOF) {
			return out, nil
		} else if err != nil {
			return nil, fmt.Errorf("rendered backup job is not valid XML: %w", err)
		}
	}
}

// replaceFile writes r to path with the given mode through a temporary file in the same directory,
// so path is either untouched or complete.
func replaceFile(path string, r io.Reader, mode os.FileMode) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if _, err := io.Copy(tmp, r); err != nil {
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
