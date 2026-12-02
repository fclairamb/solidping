package agents

import (
	"fmt"
	"os"
	"path/filepath"
)

// WriteFileAtomic replaces path with raw so a crash leaves either the old or
// the new file, never a truncated one: a temporary file in the same
// directory, fsync, rename, then fsync of the directory (issue #1177 part B).
func WriteFileAtomic(path string, raw []byte) error {
	dir := filepath.Dir(path)

	tmp, err := os.CreateTemp(dir, ".agent-keys-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary keys file: %w", err)
	}

	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		cleanup()

		return fmt.Errorf("chmod temporary keys file: %w", err)
	}

	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		cleanup()

		return fmt.Errorf("write temporary keys file: %w", err)
	}

	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()

		return fmt.Errorf("sync temporary keys file: %w", err)
	}

	if err := tmp.Close(); err != nil {
		cleanup()

		return fmt.Errorf("close temporary keys file: %w", err)
	}

	if err := os.Rename(tmpName, path); err != nil {
		cleanup()

		return fmt.Errorf("rename keys file: %w", err)
	}

	if dirHandle, err := os.Open(dir); err == nil {
		_ = dirHandle.Sync()
		_ = dirHandle.Close()
	}

	return nil
}
