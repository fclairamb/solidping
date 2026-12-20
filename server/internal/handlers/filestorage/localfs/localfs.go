// Package localfs implements the FileStorage interface backed by a
// directory on the local filesystem. Layout is "<root>/<orgUID>/<group>/<fileID>";
// no per-file metadata sidecar — the `files` table is the truth.
//
// Every access goes through an os.Root opened on Root, so no file ID, prefix
// or symlink can reach a file outside the storage directory, whatever the
// caller validated.
package localfs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/handlers/filestorage"
)

const scheme = "file://"

// Backend writes blobs under Root.
type Backend struct {
	Root string
}

// New constructs a Backend rooted at root. The directory is created on
// first write; we do not pre-create here so a misconfigured root surfaces
// as a write error rather than a startup error.
func New(root string) *Backend {
	return &Backend{Root: root}
}

// openRoot opens the storage directory, creating it when create is set.
func (b *Backend) openRoot(create bool) (*os.Root, error) {
	if create {
		if err := os.MkdirAll(b.Root, 0o750); err != nil {
			return nil, fmt.Errorf("create root: %w", err)
		}
	}

	root, err := os.OpenRoot(b.Root)
	if err != nil {
		return nil, fmt.Errorf("open root: %w", err)
	}

	return root, nil
}

// Register installs the local FS factory under the "file://" scheme. Called
// from server bootstrap.
func Register() {
	filestorage.RegisterStorageFactory(scheme, func(cfg *filestorage.Config) (filestorage.FileStorage, error) {
		root := cfg.LocalRoot
		if root == "" {
			root = "./data/files"
		}

		return New(root), nil
	})
}

// WriteFile writes the reader's bytes to Root/orgUID/group/fileID and returns
// a "file://orgUID/group/fileID" URI.
func (b *Backend) WriteFile(
	_ context.Context, orgUID uuid.UUID, group filestorage.GroupType, fileID string,
	reader io.Reader, _ filestorage.FileMetadata,
) (string, error) {
	rel := filestorage.BuildPath(orgUID, group, fileID)

	root, err := b.openRoot(true)
	if err != nil {
		return "", err
	}

	defer func() { _ = root.Close() }()

	if err = root.MkdirAll(path.Dir(rel), 0o750); err != nil {
		return "", fmt.Errorf("create dir: %w", err)
	}

	// Write to a temporary file beside the target, then rename it over: a
	// reader never sees a partial file, and a failed write (a full disk)
	// leaves the previous version in place instead of a truncated one
	// (issue #1573: a truncated agent image index).
	tmp := path.Join(path.Dir(rel), "."+path.Base(rel)+".tmp-"+uuid.NewString())

	if err := writeTemp(root, tmp, reader); err != nil {
		_ = root.Remove(tmp)

		return "", err
	}

	if err := root.Rename(tmp, rel); err != nil {
		_ = root.Remove(tmp)

		return "", fmt.Errorf("rename file: %w", err)
	}

	return scheme + rel, nil
}

// writeTemp creates name and copies the reader into it.
func writeTemp(root *os.Root, name string, reader io.Reader) error {
	file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open file: %w", err)
	}

	if _, err := io.Copy(file, reader); err != nil {
		_ = file.Close()

		return fmt.Errorf("write file: %w", err)
	}

	if err := file.Close(); err != nil {
		return fmt.Errorf("close file: %w", err)
	}

	return nil
}

// ReadFile opens the underlying file. The returned ReadCloser is the file
// itself — the caller closes it.
func (b *Backend) ReadFile(
	_ context.Context, orgUID uuid.UUID, group filestorage.GroupType, fileID string,
) (io.ReadCloser, *filestorage.FileMetadata, error) {
	rel := filestorage.BuildPath(orgUID, group, fileID)

	root, err := b.openRoot(false)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, filestorage.ErrFileNotFound
	}

	if err != nil {
		return nil, nil, err
	}

	// The file stays open after the root is closed.
	defer func() { _ = root.Close() }()

	file, err := root.Open(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, filestorage.ErrFileNotFound
		}

		return nil, nil, fmt.Errorf("open file: %w", err)
	}

	stat, err := file.Stat()
	if err != nil {
		_ = file.Close()

		return nil, nil, fmt.Errorf("stat file: %w", err)
	}

	meta := &filestorage.FileMetadata{
		Filename: path.Base(rel),
		Size:     stat.Size(),
	}

	return file, meta, nil
}

// DeleteFile removes Root/orgUID/group/fileID. A missing file is not an error.
func (b *Backend) DeleteFile(
	_ context.Context, orgUID uuid.UUID, group filestorage.GroupType, fileID string,
) error {
	root, err := b.openRoot(false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	if err != nil {
		return err
	}

	defer func() { _ = root.Close() }()

	if err := root.Remove(filestorage.BuildPath(orgUID, group, fileID)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove file: %w", err)
	}

	return nil
}

// DeletePrefix removes the directory Root/orgUID/group/prefix and everything
// under it. A directory that does not exist removes nothing and is no error.
func (b *Backend) DeletePrefix(
	_ context.Context, orgUID uuid.UUID, group filestorage.GroupType, prefix string,
) (int, error) {
	if err := filestorage.ValidatePrefix(prefix); err != nil {
		return 0, err
	}

	root, err := b.openRoot(false)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}

	if err != nil {
		return 0, err
	}

	defer func() { _ = root.Close() }()

	// io/fs paths take no trailing slash, and a prefix always ends with one.
	dir := strings.TrimSuffix(filestorage.BuildPath(orgUID, group, prefix), "/")

	count := 0

	walkErr := fs.WalkDir(root.FS(), dir, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if !entry.IsDir() {
			count++
		}

		return nil
	})
	if walkErr != nil {
		if errors.Is(walkErr, os.ErrNotExist) {
			return 0, nil
		}

		return 0, fmt.Errorf("walk dir: %w", walkErr)
	}

	if err := root.RemoveAll(dir); err != nil {
		return 0, fmt.Errorf("remove dir: %w", err)
	}

	return count, nil
}

// ParseURI splits "file://orgUID/group/fileID" back into its parts.
func (b *Backend) ParseURI(uri string) (uuid.UUID, filestorage.GroupType, string, error) {
	prefix, rest, err := filestorage.SchemeFromURI(uri)
	if err != nil {
		return uuid.Nil, "", "", err
	}

	if prefix != scheme {
		return uuid.Nil, "", "", filestorage.ErrInvalidURI
	}

	return filestorage.ParsePath(rest)
}
