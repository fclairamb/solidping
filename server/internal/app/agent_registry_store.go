package app

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/agentregistry"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage/localfs"
)

// defaultLocalStorageRoot mirrors the local file storage backend's default.
const defaultLocalStorageRoot = "./data/files"

// agentImageStore keeps the agent image in the local storage directory
// (filestorage.local_root, /data/files in the image), under
// <root>/<nil uuid>/agent-images/. It is always local, even when files go to
// S3: layers are large and the S3 backend buffers whole objects in memory.
type agentImageStore struct {
	backend filestorage.FileStorage
}

func newAgentImageStore(localRoot string) *agentImageStore {
	if localRoot == "" {
		localRoot = defaultLocalStorageRoot
	}

	return &agentImageStore{backend: localfs.New(localRoot)}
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
