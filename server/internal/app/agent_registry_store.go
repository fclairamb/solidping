package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/agentregistry"
	"github.com/fclairamb/solidping/server/internal/archive"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage"
)

// agentImageStore keeps the agent image cache in the configured file storage
// (S3, or the local directory, /data/files in the image), under
// <nil uuid>/agent-images/. On S3 every replica shares the cache, and a new
// pod without a volume can still serve the image while ghcr.io is down.
// defaultLocalRoot is the local file storage directory when none is set.
const defaultLocalRoot = "./data/files"

type agentImageStore struct {
	backend filestorage.FileStorage
}

// newAgentImageStore returns nil when the file storage cannot be built, or
// when its local directory is not writable: the registry then runs without a
// disk cache, as a plain proxy.
func newAgentImageStore(cfg *config.FileStorageConfig) agentregistry.Store {
	backend, err := filestorage.NewFileStorage(archive.StorageConfig(cfg))
	if err != nil {
		slog.Warn("agent image cache disabled: no file storage", "error", err)

		return nil
	}

	// Without this probe, an unwritable directory (a bind mount owned by
	// root while the image runs as uid 65532, which a PostgreSQL deployment
	// never notices otherwise) logs one warning per image layer after every
	// upgrade, without saying why (issue #1483).
	if cfg.Type == "local" || cfg.Type == "" {
		if err := checkLocalStorageWritable(cfg.LocalRoot); err != nil {
			slog.Error("agent image cache disabled: the file storage directory is not writable. "+
				"Uploads (logos, status-page assets, screenshots) will fail too",
				"dir", cfg.LocalRoot, "uid", os.Getuid(), "gid", os.Getgid(),
				"fix", fmt.Sprintf("chown -R %d:%d <host directory mounted on %s>, start the container "+
					"with --user, or use a named volume", os.Getuid(), os.Getgid(), cfg.LocalRoot),
				"docs", sqlite.DataDirDocsURL, "error", err)

			return nil
		}

		root := cfg.LocalRoot
		if root == "" {
			root = defaultLocalRoot
		}

		return &localAgentImageStore{
			agentImageStore: agentImageStore{backend: backend},
			dir:             filepath.Join(root, uuid.Nil.String(), string(filestorage.GroupTypeAgentImages)),
		}
	}

	return &agentImageStore{backend: backend}
}

// localAgentImageStore is the cache on the local directory. It also reports
// the volume's free space, which the registry keeps a margin of so the cache
// never fills the disk the database lives on, and lists its files, so the
// registry can sweep the blobs its index lost track of (issue #1573).
type localAgentImageStore struct {
	agentImageStore

	dir string
}

func (s *localAgentImageStore) FreeSpace(context.Context) (uint64, uint64, error) {
	root := s.dir
	for {
		if _, err := os.Stat(root); err == nil || filepath.Dir(root) == root {
			break
		}

		root = filepath.Dir(root)
	}

	return diskSpace(root)
}

func (s *localAgentImageStore) List(_ context.Context, dir string) ([]agentregistry.StoredFile, error) {
	entries, err := os.ReadDir(filepath.Join(s.dir, filepath.FromSlash(dir)))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("list agent image files: %w", err)
	}

	files := make([]agentregistry.StoredFile, 0, len(entries))

	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}

		info, err := entry.Info()
		if err != nil {
			continue
		}

		files = append(files, agentregistry.StoredFile{Name: entry.Name(), ModTime: info.ModTime()})
	}

	return files, nil
}

func (s *agentImageStore) Read(ctx context.Context, key string) (io.ReadCloser, error) {
	reader, _, err := s.backend.ReadFile(ctx, uuid.Nil, filestorage.GroupTypeAgentImages, key)
	if errors.Is(err, filestorage.ErrFileNotFound) {
		return nil, agentregistry.ErrStoreMiss
	}

	if err != nil {
		return nil, fmt.Errorf("read agent image file: %w", err)
	}

	return reader, nil
}

func (s *agentImageStore) Write(ctx context.Context, key string, reader io.Reader) error {
	if _, err := s.backend.WriteFile(
		ctx, uuid.Nil, filestorage.GroupTypeAgentImages, key, reader, filestorage.FileMetadata{},
	); err != nil {
		return fmt.Errorf("write agent image file: %w", err)
	}

	return nil
}

func (s *agentImageStore) Delete(ctx context.Context, key string) error {
	if err := s.backend.DeleteFile(ctx, uuid.Nil, filestorage.GroupTypeAgentImages, key); err != nil {
		return fmt.Errorf("delete agent image file: %w", err)
	}

	return nil
}

// checkLocalStorageWritable creates the local storage directory if needed and
// writes, then removes, a probe file in it.
func checkLocalStorageWritable(root string) error {
	if root == "" {
		root = defaultLocalRoot
	}

	if err := os.MkdirAll(root, 0o750); err != nil {
		return fmt.Errorf("create %s: %w", root, err)
	}

	probe, err := os.CreateTemp(root, ".write-check-*")
	if err != nil {
		return fmt.Errorf("write in %s: %w", root, err)
	}

	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)

	return nil
}
