package localfs_test

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/handlers/filestorage"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage/localfs"
)

func TestLocalFS_WriteRead(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	root := t.TempDir()
	backend := localfs.New(root)

	orgUID := uuid.New()
	fileID := uuid.New().String()
	payload := []byte("hello world")
	meta := filestorage.FileMetadata{
		Filename: "hello.txt",
		MimeType: "text/plain",
		Size:     int64(len(payload)),
	}

	uri, err := backend.WriteFile(
		context.Background(),
		orgUID,
		filestorage.GroupTypeReports,
		fileID,
		bytes.NewReader(payload),
		meta,
	)
	r.NoError(err)
	r.Contains(uri, "file://"+orgUID.String())

	body, _, err := backend.ReadFile(
		context.Background(),
		orgUID,
		filestorage.GroupTypeReports,
		fileID,
	)
	r.NoError(err)

	defer func() { _ = body.Close() }()

	got, err := io.ReadAll(body)
	r.NoError(err)
	r.Equal(payload, got)

	r.FileExists(filepath.Join(root, orgUID.String(), "reports", fileID))
}

func TestLocalFS_ParseURI(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	backend := localfs.New(t.TempDir())
	orgUID := uuid.New()
	fileID := uuid.New().String()
	uri := "file://" + orgUID.String() + "/reports/" + fileID

	gotOrg, gotGroup, gotFile, err := backend.ParseURI(uri)
	r.NoError(err)
	r.Equal(orgUID, gotOrg)
	r.Equal(filestorage.GroupTypeReports, gotGroup)
	r.Equal(fileID, gotFile)

	_, _, _, err = backend.ParseURI("garbage") //nolint:dogsled // signature has 4 returns
	r.Error(err)

	_, _, _, err = backend.ParseURI("s3://something") //nolint:dogsled // signature has 4 returns
	r.Error(err)
}

func TestLocalFS_ReadMissing(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	backend := localfs.New(t.TempDir())
	_, _, err := backend.ReadFile(
		context.Background(),
		uuid.New(),
		filestorage.GroupTypeReports,
		"missing",
	)
	r.ErrorIs(err, filestorage.ErrFileNotFound)
}

// TestLocalFS_DeletePrefix covers the reap of key-only blobs (spec
// 2026-11-25-01): a fileID with "/" lands in sub-directories, a prefix
// removes exactly what is under it, and another org is left alone.
func TestLocalFS_DeletePrefix(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	backend := localfs.New(t.TempDir())

	orgA, orgB := uuid.New(), uuid.New()
	write := func(org uuid.UUID, fileID string) {
		_, err := backend.WriteFile(ctx, org, filestorage.GroupTypeArchives, fileID,
			bytes.NewReader([]byte("x")), filestorage.FileMetadata{})
		r.NoError(err)
	}

	write(orgA, "check-1/2026-11-25/10.vortex")
	write(orgA, "check-1/2026-11-25.vortex")
	write(orgA, "check-2/2026-11-25/10.vortex")
	write(orgB, "check-1/2026-11-25/10.vortex")

	exists := func(org uuid.UUID, fileID string) bool {
		rc, _, err := backend.ReadFile(ctx, org, filestorage.GroupTypeArchives, fileID)
		if err != nil {
			r.ErrorIs(err, filestorage.ErrFileNotFound)

			return false
		}

		_ = rc.Close()

		return true
	}

	count, err := backend.DeletePrefix(ctx, orgA, filestorage.GroupTypeArchives, "check-1/")
	r.NoError(err)
	r.Equal(2, count)
	r.False(exists(orgA, "check-1/2026-11-25/10.vortex"))
	r.True(exists(orgA, "check-2/2026-11-25/10.vortex"))

	count, err = backend.DeletePrefix(ctx, orgA, filestorage.GroupTypeArchives, "")
	r.NoError(err)
	r.Equal(1, count)
	r.False(exists(orgA, "check-2/2026-11-25/10.vortex"))
	r.True(exists(orgB, "check-1/2026-11-25/10.vortex"), "another org must be untouched")

	count, err = backend.DeletePrefix(ctx, orgA, filestorage.GroupTypeArchives, "")
	r.NoError(err, "a group already gone is no error")
	r.Zero(count)

	for _, bad := range []string{"check-1", "../", "/abs/", "a//", "./"} {
		_, err = backend.DeletePrefix(ctx, orgA, filestorage.GroupTypeArchives, bad)
		r.ErrorIs(err, filestorage.ErrInvalidPrefix, bad)
	}
}

// TestLocalFS_StaysInsideRoot: a file ID that climbs out of the storage
// directory, or a symlink inside it pointing out, never reaches the outside
// file, whatever the caller validated.
func TestLocalFS_StaysInsideRoot(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := context.Background()

	base := t.TempDir()
	root := filepath.Join(base, "files")
	outside := filepath.Join(base, "secret.txt")
	r.NoError(os.WriteFile(outside, []byte("secret"), 0o600))

	backend := localfs.New(root)
	orgUID := uuid.New()
	group := filestorage.GroupType("g")

	// Positive control: a plain write lands inside the root.
	_, err := backend.WriteFile(ctx, orgUID, group, "ok", bytes.NewReader([]byte("x")), filestorage.FileMetadata{})
	r.NoError(err)

	climb := "../../../secret.txt"

	_, err = backend.WriteFile(ctx, orgUID, group, climb, bytes.NewReader([]byte("pwned")), filestorage.FileMetadata{})
	r.Error(err)

	_, _, err = backend.ReadFile(ctx, orgUID, group, climb)
	r.Error(err)

	r.Error(backend.DeleteFile(ctx, orgUID, group, climb))

	r.NoError(os.Symlink(outside, filepath.Join(root, orgUID.String(), string(group), "link")))

	_, _, err = backend.ReadFile(ctx, orgUID, group, "link")
	r.Error(err)

	got, err := os.ReadFile(outside)
	r.NoError(err)
	r.Equal("secret", string(got))
}

func TestLocalFS_MissingRoot(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := context.Background()
	orgUID := uuid.New()
	backend := localfs.New(filepath.Join(t.TempDir(), "absent"))

	_, _, err := backend.ReadFile(ctx, orgUID, filestorage.GroupTypeReports, "f")
	r.ErrorIs(err, filestorage.ErrFileNotFound)

	r.NoError(backend.DeleteFile(ctx, orgUID, filestorage.GroupTypeReports, "f"))

	count, err := backend.DeletePrefix(ctx, orgUID, filestorage.GroupTypeReports, "p/")
	r.NoError(err)
	r.Zero(count)

	// Writing creates the missing root.
	_, err = backend.WriteFile(
		ctx, orgUID, filestorage.GroupTypeReports, "f", bytes.NewReader([]byte("x")), filestorage.FileMetadata{},
	)
	r.NoError(err)
	r.DirExists(backend.Root)
}

func TestLocalFS_RootIsAFile(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := context.Background()
	orgUID := uuid.New()

	rootFile := filepath.Join(t.TempDir(), "root")
	r.NoError(os.WriteFile(rootFile, []byte("not a dir"), 0o600))

	backend := localfs.New(rootFile)

	_, err := backend.WriteFile(
		ctx, orgUID, filestorage.GroupTypeReports, "f", bytes.NewReader(nil), filestorage.FileMetadata{},
	)
	r.ErrorContains(err, "create root")

	_, _, err = backend.ReadFile(ctx, orgUID, filestorage.GroupTypeReports, "f")
	r.ErrorContains(err, "open root")
	r.NotErrorIs(err, filestorage.ErrFileNotFound)

	err = backend.DeleteFile(ctx, orgUID, filestorage.GroupTypeReports, "f")
	r.ErrorContains(err, "open root")

	_, err = backend.DeletePrefix(ctx, orgUID, filestorage.GroupTypeReports, "p/")
	r.ErrorContains(err, "open root")
}

func TestLocalFS_BlockedPaths(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := context.Background()
	orgUID := uuid.New()
	root := t.TempDir()
	backend := localfs.New(root)

	// A regular file where the org directory should be: the directory cannot be created.
	r.NoError(os.WriteFile(filepath.Join(root, orgUID.String()), []byte("x"), 0o600))

	_, err := backend.WriteFile(
		ctx, orgUID, filestorage.GroupTypeReports, "f", bytes.NewReader(nil), filestorage.FileMetadata{},
	)
	r.ErrorContains(err, "create dir")

	// A directory where the file should be: the written file cannot replace it.
	otherOrg := uuid.New()
	r.NoError(os.MkdirAll(filepath.Join(root, otherOrg.String(), "reports", "f"), 0o750))

	_, err = backend.WriteFile(
		ctx, otherOrg, filestorage.GroupTypeReports, "f", bytes.NewReader(nil), filestorage.FileMetadata{},
	)
	r.ErrorContains(err, "rename file")

	// Removing a non-empty directory as a file is a real error, not "not found".
	r.NoError(os.WriteFile(filepath.Join(root, otherOrg.String(), "reports", "f", "child"), []byte("x"), 0o600))
	r.ErrorContains(backend.DeleteFile(ctx, otherOrg, filestorage.GroupTypeReports, "f"), "remove file")
}

// failingReader returns some bytes, then an error, like a disk filling up in
// the middle of a copy.
type failingReader struct{ sent bool }

func (f *failingReader) Read(p []byte) (int, error) {
	if f.sent {
		return 0, io.ErrUnexpectedEOF
	}

	f.sent = true

	return copy(p, "partial"), nil
}

// TestLocalFS_FailedWriteKeepsThePreviousFile: a write that fails half-way
// leaves the previous content whole and no temporary file behind (issue
// #1573: a full disk truncated the agent image index, losing track of 900 MB
// of cached layers).
func TestLocalFS_FailedWriteKeepsThePreviousFile(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := context.Background()
	root := t.TempDir()
	backend := localfs.New(root)
	orgUID := uuid.New()

	_, err := backend.WriteFile(ctx, orgUID, filestorage.GroupTypeAgentImages, "index.json",
		bytes.NewReader([]byte(`{"versions":{}}`)), filestorage.FileMetadata{})
	r.NoError(err)

	_, err = backend.WriteFile(ctx, orgUID, filestorage.GroupTypeAgentImages, "index.json",
		&failingReader{}, filestorage.FileMetadata{})
	r.Error(err)

	reader, _, err := backend.ReadFile(ctx, orgUID, filestorage.GroupTypeAgentImages, "index.json")
	r.NoError(err)

	body, err := io.ReadAll(reader)
	r.NoError(reader.Close())
	r.NoError(err)
	r.JSONEq(`{"versions":{}}`, string(body), "the previous content is intact")

	entries, err := os.ReadDir(filepath.Join(root, orgUID.String(), string(filestorage.GroupTypeAgentImages)))
	r.NoError(err)
	r.Len(entries, 1, "no temporary file left")
}
