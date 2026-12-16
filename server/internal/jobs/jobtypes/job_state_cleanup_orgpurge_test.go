package jobtypes

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/files"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage/localfs"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

type orgPurgeFixture struct {
	t       *testing.T
	r       *require.Assertions
	dbSvc   *sqlite.Service
	cfg     *config.Config
	files   *files.Service
	backend *localfs.Backend
	root    string
	jctx    *jobdef.JobContext
}

func newOrgPurgeFixture(t *testing.T) *orgPurgeFixture {
	t.Helper()

	localfs.Register()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	root := t.TempDir()
	cfg := &config.Config{}
	cfg.FileStorage.Type = "local"
	cfg.FileStorage.LocalRoot = root

	return &orgPurgeFixture{
		t: t, r: r, dbSvc: dbSvc, cfg: cfg, root: root,
		files:   files.NewService(dbSvc, cfg),
		backend: localfs.New(root),
		jctx:    &jobdef.JobContext{DBService: dbSvc, AppConfig: cfg, Logger: slog.Default()},
	}
}

func (f *orgPurgeFixture) createOrg(slug string) *models.Organization {
	org := models.NewOrganization(slug, "Acme")
	f.r.NoError(f.dbSvc.CreateOrganization(f.t.Context(), org))

	return org
}

// softDeleteOrg marks the org deleted past the 30-day grace.
func (f *orgPurgeFixture) softDeleteOrg(org *models.Organization) {
	_, err := f.dbSvc.DB().NewUpdate().Model((*models.Organization)(nil)).
		Set("deleted_at = ?", time.Now().Add(-deletedOrgGrace-24*time.Hour)).
		Where("uid = ?", org.UID).
		Exec(f.t.Context())
	f.r.NoError(err)
}

func (f *orgPurgeFixture) createFile(
	org *models.Organization, group filestorage.GroupType, name string, opts ...files.CreateFileOption,
) *models.File {
	file, err := f.files.CreateFile(f.t.Context(), uuid.MustParse(org.UID), group, name, "image/png", nil,
		strings.NewReader("png"), 3, opts...)
	f.r.NoError(err)

	return file
}

func (f *orgPurgeFixture) writeBlob(orgUID uuid.UUID, group filestorage.GroupType, fileID string) string {
	_, err := f.backend.WriteFile(f.t.Context(), orgUID, group, fileID, strings.NewReader("blob"),
		filestorage.FileMetadata{Filename: fileID, Size: 4})
	f.r.NoError(err)

	return filepath.Join(f.root, filestorage.BuildPath(orgUID, group, fileID))
}

// blobPath is where the local backend keeps a file row's blob.
func (f *orgPurgeFixture) blobPath(file *models.File) string {
	orgUID, group, fileID, err := f.backend.ParseURI(file.FileURI)
	f.r.NoError(err)

	return filepath.Join(f.root, filestorage.BuildPath(orgUID, group, fileID))
}

func (f *orgPurgeFixture) orgRowExists(orgUID string) bool {
	count, err := f.dbSvc.DB().NewSelect().Model((*models.Organization)(nil)).
		Where("uid = ?", orgUID).Count(f.t.Context())
	f.r.NoError(err)

	return count > 0
}

func (f *orgPurgeFixture) fileRowCount(orgUID string) int {
	count, err := f.dbSvc.DB().NewSelect().Model((*models.File)(nil)).
		Where("organization_uid = ?", orgUID).Count(f.t.Context())
	f.r.NoError(err)

	return count
}

// TestSweepDeletedOrganizations_ReapsStoredFiles is the spec 2026-12-16-35
// test: the purge of a deleted organization removes its blobs from storage,
// soft-deleted rows and row-less blobs included, and leaves a live
// organization and the instance-wide agent images alone.
func TestSweepDeletedOrganizations_ReapsStoredFiles(t *testing.T) {
	t.Parallel()

	f := newOrgPurgeFixture(t)
	r := f.r

	gone := f.createOrg("acme-gone")
	goneUUID := uuid.MustParse(gone.UID)

	screenshot := f.createFile(gone, filestorage.GroupTypeScreenshots, "shot.png")
	report := f.createFile(gone, filestorage.GroupTypeReports, "report.png")
	logo := f.createFile(gone, filestorage.GroupTypeStatusPageAssets, "logo.png",
		files.WithTopic("status-pages/"+uuid.NewString()+"/logo"))
	attachment := f.createFile(gone, filestorage.GroupTypeScreenshots, "incident.png",
		files.WithTopic("incidents/"+uuid.NewString()+"/screenshot"))
	softDeleted := f.createFile(gone, filestorage.GroupTypeScreenshots, "old.png")
	r.NoError(f.dbSvc.DeleteFile(f.t.Context(), gone.UID, softDeleted.UID))

	goneBlobs := []string{
		f.blobPath(screenshot), f.blobPath(report), f.blobPath(logo),
		f.blobPath(attachment), f.blobPath(softDeleted),
		f.writeBlob(goneUUID, filestorage.GroupTypeCheckState, "run/state.json"),
	}

	live := f.createOrg("acme-live")
	liveShot := f.createFile(live, filestorage.GroupTypeScreenshots, "live.png")
	liveReport := f.createFile(live, filestorage.GroupTypeReports, "live-report.png")
	agentImage := f.writeBlob(uuid.Nil, filestorage.GroupTypeAgentImages, "manifests/latest")

	for _, path := range goneBlobs {
		_, err := os.Stat(path)
		r.NoError(err, "seeded blob %s must exist", path)
	}

	f.softDeleteOrg(gone)
	sweepDeletedOrganizations(f.t.Context(), f.jctx)

	for _, path := range goneBlobs {
		_, err := os.Stat(path)
		r.ErrorIs(err, os.ErrNotExist, "blob %s of the purged org must be gone", path)
	}

	r.False(f.orgRowExists(gone.UID), "the purged org row must be gone")
	r.Zero(f.fileRowCount(gone.UID), "the purged org's file rows must be gone")

	// Positive control: the live org and the agent images are untouched.
	for _, file := range []*models.File{liveShot, liveReport} {
		body, err := f.files.OpenContent(f.t.Context(), file)
		r.NoError(err, "the live org's file %s must still be readable", file.Name)

		content, err := io.ReadAll(body)
		r.NoError(err)
		r.NoError(body.Close())
		r.Equal("png", string(content))
	}

	content, err := os.ReadFile(agentImage)
	r.NoError(err, "the agent images are not org-owned and must survive")
	r.Equal("blob", string(content))

	r.True(f.orgRowExists(live.UID))
	r.Equal(2, f.fileRowCount(live.UID))
}

// failingStorage is a backend whose DeleteFile fails while fail is set.
type failingStorage struct {
	fail *atomic.Bool
}

const failingScheme = "failfs-orgpurge://"

var errFailingDelete = errors.New("storage unavailable")

func (s *failingStorage) WriteFile(
	context.Context, uuid.UUID, filestorage.GroupType, string, io.Reader, filestorage.FileMetadata,
) (string, error) {
	return "", errFailingDelete
}

func (s *failingStorage) ReadFile(
	context.Context, uuid.UUID, filestorage.GroupType, string,
) (io.ReadCloser, *filestorage.FileMetadata, error) {
	return nil, nil, errFailingDelete
}

func (s *failingStorage) ParseURI(uri string) (uuid.UUID, filestorage.GroupType, string, error) {
	return filestorage.ParsePath(strings.TrimPrefix(uri, failingScheme))
}

func (s *failingStorage) DeleteFile(context.Context, uuid.UUID, filestorage.GroupType, string) error {
	if s.fail.Load() {
		return errFailingDelete
	}

	return nil
}

func (s *failingStorage) DeletePrefix(context.Context, uuid.UUID, filestorage.GroupType, string) (int, error) {
	return 0, nil
}

// TestSweepDeletedOrganizations_StorageErrorKeepsRows: when a blob cannot be
// deleted, the org's rows stay so the next run can find the blob again, and
// that next run purges it.
func TestSweepDeletedOrganizations_StorageErrorKeepsRows(t *testing.T) {
	t.Parallel()

	fail := &atomic.Bool{}
	fail.Store(true)
	filestorage.RegisterStorageFactory(failingScheme,
		func(*filestorage.Config) (filestorage.FileStorage, error) {
			return &failingStorage{fail: fail}, nil
		})

	f := newOrgPurgeFixture(t)
	r := f.r

	org := f.createOrg("acme-failing")
	file := f.createFile(org, filestorage.GroupTypeScreenshots, "shot.png")

	_, err := f.dbSvc.DB().NewUpdate().Model((*models.File)(nil)).
		Set("file_uri = ?", failingScheme+filestorage.BuildPath(
			uuid.MustParse(org.UID), filestorage.GroupTypeScreenshots, "shot.png")).
		Where("uid = ?", file.UID).
		Exec(f.t.Context())
	r.NoError(err)

	f.softDeleteOrg(org)
	sweepDeletedOrganizations(f.t.Context(), f.jctx)

	r.True(f.orgRowExists(org.UID), "a failed reap must not purge the org")
	r.Equal(1, f.fileRowCount(org.UID), "its file rows must stay for the retry")

	fail.Store(false)
	sweepDeletedOrganizations(f.t.Context(), f.jctx)

	r.False(f.orgRowExists(org.UID), "the next run retries and purges the org")
	r.Zero(f.fileRowCount(org.UID))
}

// TestSweepDeletedOrganizations_NoConfigKeepsRows: without a storage
// configuration the blobs cannot be found, so nothing is purged.
func TestSweepDeletedOrganizations_NoConfigKeepsRows(t *testing.T) {
	t.Parallel()

	f := newOrgPurgeFixture(t)
	org := f.createOrg("acme-noconfig")
	f.softDeleteOrg(org)

	f.jctx.AppConfig = nil
	sweepDeletedOrganizations(f.t.Context(), f.jctx)

	f.r.True(f.orgRowExists(org.UID))
}
