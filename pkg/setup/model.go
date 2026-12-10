// Package setup holds the steps that prepare a machine to run whatsapp-mcp.
package setup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/swade1987/whatsapp-mcp/pkg/transcribe"
)

// EnsureModel makes sure the Whisper model is present at transcribe.ModelPath(stateDir), fetching it
// from url with get only if it is absent. A file there of any size other than ModelSize counts as
// absent and is replaced; a correctly sized file is not re-hashed. Callers pass ModelURL and GetModel;
// the parameters exist for tests.
// The state and models directories are made private (0700) even if they already exist, because the
// state directory holds transcripts of the user's messages.
// The download goes to a ".part" file that is renamed into place only once get succeeds, so a failed
// or interrupted download never leaves a truncated model behind. downloaded reports whether get ran.
func EnsureModel(
	ctx context.Context, stateDir, url string, get Getter,
) (path string, downloaded bool, err error) {
	model := transcribe.ModelPath(stateDir)
	for _, dir := range []string{stateDir, filepath.Dir(model)} {
		// MkdirAll leaves an existing directory's mode alone, so tighten it explicitly.
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", false, fmt.Errorf("create %s: %w", dir, err)
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return "", false, fmt.Errorf("make %s private: %w", dir, err)
		}
	}
	if info, err := os.Stat(model); err == nil {
		if info.Mode().IsRegular() && info.Size() == ModelSize {
			return model, false, nil
		}
		// Anything else at the model path (a truncated file, say) is replaced by a fresh download.
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", false, fmt.Errorf("check for model: %w", err)
	}
	if err := download(ctx, url, model, get); err != nil {
		return "", false, err
	}
	return model, true, nil
}

// download fetches url into dst via dst+".part", removing the partial file on any failure.
func download(ctx context.Context, url, dst string, get Getter) (err error) {
	part := dst + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create %s: %w", part, err)
	}
	defer func() {
		if err != nil {
			_ = f.Close()
			_ = os.Remove(part)
		}
	}()
	if err := get(ctx, url, f); err != nil {
		return fmt.Errorf("download model: %w", err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("flush %s: %w", part, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close %s: %w", part, err)
	}
	if err := os.Rename(part, dst); err != nil {
		return fmt.Errorf("move model into place: %w", err)
	}
	return nil
}
