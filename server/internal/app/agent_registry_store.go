package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/agentregistry"
	"github.com/fclairamb/solidping/server/internal/archive"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage"
)

// agentImageStore keeps the agent image cache in the configured file storage
// (S3, or the local directory, /data/files in the image), under
// <nil uuid>/agent-images/. On S3 every replica shares the cache, and a new
// pod without a volume can still serve the image while ghcr.io is down.
type agentImageStore struct {
	backend filestorage.FileStorage
}

// newAgentImageStore returns nil when the file storage cannot be built: the
// registry then runs without a disk cache, as a plain proxy.
func newAgentImageStore(cfg *config.FileStorageConfig) agentregistry.Store {
	backend, err := filestorage.NewFileStorage(archive.StorageConfig(cfg))
	if err != nil {
		slog.Warn("agent image cache disabled: no file storage", "error", err)

		return nil
	}

	return &agentImageStore{backend: backend}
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
