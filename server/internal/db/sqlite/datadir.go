package sqlite

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// DataDirDocsURL documents how to give the server a writable data directory,
// bind-mount ownership in Docker being the usual culprit (issue #1306).
const DataDirDocsURL = "https://solidping.io/docs/installation/docker#data-directory-permissions"

// ErrDataDirNotWritable is returned when the process cannot write to the
// SQLite data directory or to an existing database file.
var ErrDataDirNotWritable = errors.New("data directory not writable")

// checkDataDirWritable fails early, with an explanation, when the database
// cannot be written. Without it SQLite only reports "unable to open database
// file (14)" on its first statement, which says nothing about the cause: in
// Docker, a bind-mounted host directory owned by root while the image runs as
// uid 65532.
func checkDataDirWritable(dataDir, dbPath string) error {
	probe, err := os.CreateTemp(dataDir, ".write-check-*")
	if err != nil {
		return dataDirError(dataDir, err)
	}

	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)

	// The directory can be writable while an existing database (or its WAL
	// files) belongs to another user, e.g. after a restore done as root.
	for _, path := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		file, openErr := os.OpenFile(path, os.O_RDWR, 0) //nolint:gosec // path built from the configured data dir
		if errors.Is(openErr, os.ErrNotExist) {
			continue
		}

		if openErr != nil {
			return dataDirError(filepath.Dir(path), fmt.Errorf("%s: %w", filepath.Base(path), openErr))
		}

		_ = file.Close()
	}

	return nil
}

func dataDirError(dataDir string, cause error) error {
	return fmt.Errorf(
		"%w: SolidPing (uid %d, gid %d) cannot write to %q (%w). "+
			"With Docker and a bind mount, the host directory keeps its host ownership: "+
			"run `chown -R %d:%d <host directory>`, start the container with --user, "+
			"or use a named volume. See %s",
		ErrDataDirNotWritable, os.Getuid(), os.Getgid(), dataDir, cause,
		os.Getuid(), os.Getgid(), DataDirDocsURL,
	)
}
