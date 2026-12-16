package files

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage/localfs"
)

func newReapTestDB(ctx context.Context, t *testing.T) (*sqlite.Service, *models.Organization) {
	t.Helper()

	localfs.Register()

	r := require.New(t)
	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("acme-reap", "Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	return dbSvc, org
}

func localConfig(root string) *config.Config {
	cfg := &config.Config{}
	cfg.FileStorage.Type = "local"
	cfg.FileStorage.LocalRoot = root

	return cfg
}

// TestReapOrganization_Pages reaps more rows than one page holds, and counts
// every blob removed, rows and row-less blobs alike.
func TestReapOrganization_Pages(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	dbSvc, org := newReapTestDB(ctx, t)
	root := t.TempDir()
	cfg := localConfig(root)
	orgUUID := uuid.MustParse(org.UID)

	rows := make([]*models.File, 0, reapPageSize+1)
	for range reapPageSize + 1 {
		rows = append(rows, models.NewFile(org.UID, "x.png", "image/png",
			"file://"+filestorage.BuildPath(orgUUID, filestorage.GroupTypeScreenshots, uuid.NewString()), 1, nil))
	}

	_, err := dbSvc.DB().NewInsert().Model(&rows).Exec(ctx)
	r.NoError(err)

	backend := localfs.New(root)
	last := rows[len(rows)-1]
	_, group, fileID, err := backend.ParseURI(last.FileURI)
	r.NoError(err)
	_, err = backend.WriteFile(ctx, orgUUID, group, fileID, strings.NewReader("x"), filestorage.FileMetadata{})
	r.NoError(err)

	_, err = backend.WriteFile(ctx, orgUUID, filestorage.GroupTypeArchives, "c/2026-12-01.vortex",
		strings.NewReader("x"), filestorage.FileMetadata{})
	r.NoError(err)

	reaped, err := ReapOrganization(ctx, dbSvc, cfg, org.UID)
	r.NoError(err)
	r.Equal(reapPageSize+2, reaped, "every row of every page, plus the row-less archive")

	_, err = os.Stat(filepath.Join(root, filestorage.BuildPath(orgUUID, group, fileID)))
	r.ErrorIs(err, os.ErrNotExist, "the blob of the second page's row must be gone")
}

// TestReapOrganization_Errors covers every way the reap refuses to report
// success, so the caller keeps the rows.
func TestReapOrganization_Errors(t *testing.T) {
	t.Parallel()

	t.Run("no config", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		dbSvc, org := newReapTestDB(ctx, t)
		_, err := ReapOrganization(ctx, dbSvc, nil, org.UID)
		require.ErrorIs(t, err, ErrNoStorageConfig)
	})

	t.Run("bad org uid", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		dbSvc, _ := newReapTestDB(ctx, t)
		_, err := ReapOrganization(ctx, dbSvc, localConfig(t.TempDir()), "not-a-uuid")
		require.Error(t, err)
	})

	t.Run("list fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		dbSvc, org := newReapTestDB(ctx, t)
		require.NoError(t, dbSvc.Close())

		_, err := ReapOrganization(ctx, dbSvc, localConfig(t.TempDir()), org.UID)
		require.ErrorContains(t, err, "list organization files")
	})

	t.Run("unknown backend in a row", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		dbSvc, org := newReapTestDB(ctx, t)
		row := models.NewFile(org.UID, "x.png", "image/png", "nope-reap://x", 1, nil)
		require.NoError(t, dbSvc.CreateFile(ctx, row))

		_, err := ReapOrganization(ctx, dbSvc, localConfig(t.TempDir()), org.UID)
		require.ErrorIs(t, err, filestorage.ErrUnknownBackend)
	})

	t.Run("unparsable row uri", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		dbSvc, org := newReapTestDB(ctx, t)
		row := models.NewFile(org.UID, "x.png", "image/png", "file://garbage", 1, nil)
		require.NoError(t, dbSvc.CreateFile(ctx, row))

		_, err := ReapOrganization(ctx, dbSvc, localConfig(t.TempDir()), org.UID)
		require.ErrorIs(t, err, filestorage.ErrInvalidURI)
	})

	t.Run("blob delete fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		dbSvc, org := newReapTestDB(ctx, t)
		root := filepath.Join(t.TempDir(), "not-a-dir")
		require.NoError(t, os.WriteFile(root, []byte("x"), 0o600))

		row := models.NewFile(org.UID, "x.png", "image/png",
			"file://"+filestorage.BuildPath(uuid.MustParse(org.UID), filestorage.GroupTypeScreenshots, "x.png"), 1, nil)
		require.NoError(t, dbSvc.CreateFile(ctx, row))

		_, err := ReapOrganization(ctx, dbSvc, localConfig(root), org.UID)
		require.ErrorContains(t, err, "delete blob")
	})

	t.Run("unsupported current backend", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		dbSvc, org := newReapTestDB(ctx, t)
		cfg := localConfig(t.TempDir())
		cfg.FileStorage.Type = "bogus"

		_, err := ReapOrganization(ctx, dbSvc, cfg, org.UID)
		require.ErrorIs(t, err, filestorage.ErrUnsupportedBackend)
	})

	t.Run("prefix delete fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		dbSvc, org := newReapTestDB(ctx, t)
		root := filepath.Join(t.TempDir(), "not-a-dir")
		require.NoError(t, os.WriteFile(root, []byte("x"), 0o600))

		_, err := ReapOrganization(ctx, dbSvc, localConfig(root), org.UID)
		require.ErrorContains(t, err, "delete reports blobs")
	})
}
