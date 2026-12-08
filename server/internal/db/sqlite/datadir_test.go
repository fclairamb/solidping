package sqlite

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCheckDataDirWritable(t *testing.T) {
	t.Parallel()

	t.Run("writable directory", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, checkDataDirWritable(dir, filepath.Join(dir, "solidping.db")))

		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		require.Empty(t, entries, "the probe file must be removed")
	})

	t.Run("read-only directory", func(t *testing.T) {
		t.Parallel()

		if os.Getuid() == 0 {
			t.Skip("root ignores directory permissions")
		}

		dir := t.TempDir()
		require.NoError(t, os.Chmod(dir, 0o555))       //nolint:gosec // test needs a read-only dir
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // restore for TempDir cleanup

		err := checkDataDirWritable(dir, filepath.Join(dir, "solidping.db"))
		require.ErrorIs(t, err, ErrDataDirNotWritable)
		require.ErrorContains(t, err, DataDirDocsURL)
		require.ErrorContains(t, err, "chown")
	})

	t.Run("read-only database file", func(t *testing.T) {
		t.Parallel()

		if os.Getuid() == 0 {
			t.Skip("root ignores file permissions")
		}

		dir := t.TempDir()
		dbPath := filepath.Join(dir, "solidping.db")
		require.NoError(t, os.WriteFile(dbPath, nil, 0o400))

		err := checkDataDirWritable(dir, dbPath)
		require.ErrorIs(t, err, ErrDataDirNotWritable)
		require.ErrorContains(t, err, "solidping.db")
	})
}
