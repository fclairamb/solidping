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
