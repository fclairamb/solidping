package app

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agentregistry"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage/localfs"
)

// TestAgentImageStore: the agent image is kept in the configured file
// storage, nested keys included, and a missing key is a store miss.
func TestAgentImageStore(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	localfs.Register()

	root := t.TempDir()
	store := newAgentImageStore(&config.FileStorageConfig{Type: "local", LocalRoot: root})
	r.NotNil(store)
	ctx := t.Context()

	_, err := store.Read(ctx, "blobs/abc")
	r.ErrorIs(err, agentregistry.ErrStoreMiss)

	r.NoError(store.Write(ctx, "blobs/abc", strings.NewReader("layer")))

	reader, err := store.Read(ctx, "blobs/abc")
	r.NoError(err)

	body, err := io.ReadAll(reader)
	r.NoError(err)
	r.NoError(reader.Close())
	r.Equal("layer", string(body))

	_, err = os.Stat(filepath.Join(root, "00000000-0000-0000-0000-000000000000", "agent-images", "blobs", "abc"))
	r.NoError(err, "stored under the nil org's agent-images group")

	r.NoError(store.Delete(ctx, "blobs/abc"))

	_, err = store.Read(ctx, "blobs/abc")
	r.ErrorIs(err, agentregistry.ErrStoreMiss)

	r.Nil(newAgentImageStore(&config.FileStorageConfig{Type: "ftp"}), "no cache without a file storage")
}

// TestLocalAgentImageStoreDiskAndListing: the local cache reports its volume's
// free space and lists its files, so the registry keeps a free-space margin
// and sweeps orphaned blobs (issue #1573).
func TestLocalAgentImageStoreDiskAndListing(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	localfs.Register()

	store := newAgentImageStore(&config.FileStorageConfig{Type: "local", LocalRoot: t.TempDir()})
	ctx := t.Context()

	lister, ok := store.(agentregistry.Lister)
	r.True(ok, "the local store can list")

	files, err := lister.List(ctx, "blobs")
	r.NoError(err)
	r.Empty(files, "nothing cached yet")

	r.NoError(store.Write(ctx, "blobs/abc", strings.NewReader("layer")))
	r.NoError(store.Write(ctx, "blobs/abc.ok", strings.NewReader("sha256:abc")))

	files, err = lister.List(ctx, "blobs")
	r.NoError(err)
	r.Len(files, 2)

	if _, _, unsupported := diskSpace("."); unsupported != nil {
		return
	}

	reporter, ok := store.(agentregistry.SpaceReporter)
	r.True(ok, "the local store reports its free space")

	free, total, err := reporter.FreeSpace(ctx)
	r.NoError(err)
	r.Positive(total)
	r.LessOrEqual(free, total)
}

// TestAgentImageStoreUnwritable: a local storage directory the server cannot
// create or write disables the cache once at startup (issue #1483), rather
// than failing on every layer. A path under a regular file fails for every
// user, root included.
func TestAgentImageStoreUnwritable(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	localfs.Register()

	notADir := filepath.Join(t.TempDir(), "file")
	r.NoError(os.WriteFile(notADir, nil, 0o600))

	root := filepath.Join(notADir, "files")
	r.Error(checkLocalStorageWritable(root))
	r.Nil(newAgentImageStore(&config.FileStorageConfig{Type: "local", LocalRoot: root}))

	writable := filepath.Join(t.TempDir(), "files")
	r.NoError(checkLocalStorageWritable(writable), "positive control")
	r.NotNil(newAgentImageStore(&config.FileStorageConfig{Type: "local", LocalRoot: writable}))

	entries, err := os.ReadDir(writable)
	r.NoError(err)
	r.Empty(entries, "the probe file is removed")
}
