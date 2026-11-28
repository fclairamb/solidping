package results

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/archive"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage/localfs"
)

// archiveEnv is a SQLite database with one org and one check, plus a local
// archive storage.
type archiveEnv struct {
	db      db.Service
	org     *models.Organization
	check   *models.Check
	storage filestorage.FileStorage
}

func newArchiveEnv(t *testing.T) *archiveEnv {
	t.Helper()

	dbSvc, ctx := newNeighborsTestDB(t)
	r := require.New(t)

	org := models.NewOrganization("archive-read-org", "")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	return &archiveEnv{
		db: dbSvc, org: org, check: newBareCheck(ctx, dbSvc, r, org.UID, "archive-read-check"),
		storage: localfs.New(t.TempDir()),
	}
}

func (e *archiveEnv) service(withArchive bool) *Service {
	svc := NewService(e.db, nil)
	if withArchive {
		svc.SetArchiveReader(archive.NewReader(e.storage))
	}

	return svc
}

// v7At returns a UUIDv7 whose embedded timestamp is at.
func v7At(at time.Time) string {
	var id uuid.UUID

	ms := uint64(at.UnixMilli())
	for i := range 6 {
		id[i] = byte(ms >> (8 * (5 - i)))
	}

	id[6], id[7], id[8], id[9] = 0x70, byte(ms)^0x5a, 0x80, byte(ms>>3)

	return id.String()
}

// archiveRaw archives one raw "down" result of the env's check at the given
// time, as a compaction would have, and returns its uid.
func (e *archiveEnv) archiveRaw(t *testing.T, orgUID, checkUID string, at time.Time) string {
	t.Helper()

	status := int(models.ResultStatusDown)
	res := &models.Result{
		UID: v7At(at), OrganizationUID: orgUID, CheckUID: checkUID, PeriodType: models.PeriodTypeRaw,
		PeriodStart: at, Status: &status, CreatedAt: at,
		Output: models.JSONMap{"error": "boom " + at.Format(time.RFC3339)},
	}

	require.NoError(t, archive.New(e.storage).Archive(
		t.Context(), orgUID, checkUID, models.PeriodTypeHour, at.Truncate(time.Hour), []*models.Result{res}))

	return res.UID
}

func (e *archiveEnv) addHourRollup(t *testing.T, at time.Time, total int) {
	t.Helper()

	end := at.Add(time.Hour - time.Millisecond)
	status := int(models.ResultStatusUp)
	res := &models.Result{
		UID: uuid.Must(uuid.NewV7()).String(), OrganizationUID: e.org.UID, CheckUID: e.check.UID,
		PeriodType: models.PeriodTypeHour, PeriodStart: at, PeriodEnd: &end, Status: &status,
		TotalChecks: &total, SuccessfulChecks: &total, CreatedAt: at,
	}
	require.NoError(t, e.db.CreateResult(t.Context(), res))
}

func hoursAgo(hours int) time.Time {
	return time.Now().UTC().Add(-time.Duration(hours) * time.Hour).Truncate(time.Second)
}

func TestGetResult_ArchivedRowReturnsRawWithOutput(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newArchiveEnv(t)
	at := hoursAgo(24 * 20)
	first := env.archiveRaw(t, env.org.UID, env.check.UID, at)
	second := env.archiveRaw(t, env.org.UID, env.check.UID, at.Add(time.Minute))
	third := env.archiveRaw(t, env.org.UID, env.check.UID, at.Add(2*time.Minute))

	resp, err := env.service(true).GetResult(t.Context(), env.org.Slug, env.check.UID, second, nil)
	r.NoError(err)
	r.Nil(resp.Fallback)
	r.Equal(second, resp.UID)
	r.Equal(models.PeriodTypeRaw, resp.PeriodType)
	r.Equal("down", resp.Status)
	r.Contains(resp.Output["error"], "boom")
	r.Equal(first, resp.PreviousUID)
	r.Equal(third, resp.NextUID)

	edge, err := env.service(true).GetResult(t.Context(), env.org.Slug, env.check.UID, first, nil)
	r.NoError(err)
	r.Empty(edge.PreviousUID, "omitted at the edge of the files read")
}

func TestGetResult_ArchiveOffOrFileMissingFallsBackToRollup(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newArchiveEnv(t)
	at := hoursAgo(24 * 20)
	uid := v7At(at.Add(time.Minute))
	env.addHourRollup(t, at.Truncate(time.Hour), 60)

	// Archiving off: the covering hour rollup, as before.
	resp, err := env.service(false).GetResult(t.Context(), env.org.Slug, env.check.UID, uid, nil)
	r.NoError(err)
	r.NotNil(resp.Fallback)
	r.Equal("rolled_up_to_hour", resp.Fallback.Reason)

	// Archiving on, but the file is gone: same fallback, no error.
	resp, err = env.service(true).GetResult(t.Context(), env.org.Slug, env.check.UID, uid, nil)
	r.NoError(err)
	r.NotNil(resp.Fallback)
}

func TestGetResult_ArchivedRowOfAnotherOrgIsNotFound(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newArchiveEnv(t)

	otherOrg := models.NewOrganization("archive-read-other", "")
	r.NoError(env.db.CreateOrganization(t.Context(), otherOrg))
	otherCheck := newBareCheck(t.Context(), env.db, r, otherOrg.UID, "other-check")

	foreign := env.archiveRaw(t, otherOrg.UID, otherCheck.UID, hoursAgo(24*20))

	_, err := env.service(true).GetResult(t.Context(), env.org.Slug, env.check.UID, foreign, nil)
	r.ErrorIs(err, ErrResultNotFound)
}

func (e *archiveEnv) rawListOpts(from, until time.Time, size int) *ListResultsOptions {
	return &ListResultsOptions{
		Checks: []string{e.check.UID}, PeriodTypes: []string{models.PeriodTypeRaw},
		PeriodStartAfter: &from, PeriodEndBefore: &until, Size: size, With: []string{"output", "region"},
	}
}

func TestListResults_RawPastWindowReadsArchive(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newArchiveEnv(t)
	at := hoursAgo(24 * 20)

	want := make([]string, 0, 3)
	for i := range 3 {
		want = append([]string{env.archiveRaw(t, env.org.UID, env.check.UID, at.Add(time.Duration(i)*time.Minute))}, want...)
	}

	svc := env.service(true)
	opts := env.rawListOpts(at.Add(-time.Hour), at.Add(time.Hour), 2)

	page1, err := svc.ListResults(t.Context(), env.org.Slug, opts)
	r.NoError(err)
	r.Equal("archive", page1.Window.Source)
	r.False(page1.Window.Clamped)
	r.Len(page1.Data, 2)
	r.NotEmpty(page1.Pagination.Cursor)
	r.Contains(page1.Data[0].Output["error"], "boom")

	opts.Cursor = page1.Pagination.Cursor
	page2, err := svc.ListResults(t.Context(), env.org.Slug, opts)
	r.NoError(err)
	r.Len(page2.Data, 1)
	r.Empty(page2.Pagination.Cursor)

	got := []string{page1.Data[0].UID, page1.Data[1].UID, page2.Data[0].UID}
	r.Equal(want, got, "newest first, each row once across the two pages")

	opts.Cursor = ""
	opts.Statuses = []string{"up"}
	filtered, err := svc.ListResults(t.Context(), env.org.Slug, opts)
	r.NoError(err)
	r.Empty(filtered.Data, "the status filter applies in memory")
}

func TestListResults_WindowStraddlingRetentionEdgeHasNoDuplicate(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newArchiveEnv(t)

	old := env.archiveRaw(t, env.org.UID, env.check.UID, hoursAgo(24*5))

	// A recent row the DB still has, also present in the archive (late row).
	recentAt := hoursAgo(1)
	status := int(models.ResultStatusDown)
	recent := &models.Result{
		UID: v7At(recentAt), OrganizationUID: env.org.UID, CheckUID: env.check.UID,
		PeriodType: models.PeriodTypeRaw, PeriodStart: recentAt, Status: &status, CreatedAt: recentAt,
	}
	r.NoError(env.db.CreateResult(t.Context(), recent))
	env.archiveRaw(t, env.org.UID, env.check.UID, recentAt)

	resp, err := env.service(true).ListResults(t.Context(), env.org.Slug,
		env.rawListOpts(hoursAgo(24*10), time.Now().UTC().Add(time.Minute), 10))
	r.NoError(err)
	r.Equal("archive", resp.Window.Source)

	uids := make([]string, 0, len(resp.Data))
	for _, row := range resp.Data {
		uids = append(uids, row.UID)
	}

	r.Equal([]string{recent.UID, old}, uids)
}

// failingStorage fails the test as soon as it is read.
type failingStorage struct {
	filestorage.FileStorage

	t *testing.T
}

func (f failingStorage) ReadFile(context.Context, uuid.UUID, filestorage.GroupType, string,
) (io.ReadCloser, *filestorage.FileMetadata, error) {
	f.t.Helper()
	f.t.Fatal("the storage must not be read")

	return nil, nil, nil
}

func TestListResults_ArchiveLimitsCheckedBeforeStorage(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newArchiveEnv(t)
	svc := NewService(env.db, nil)
	svc.SetArchiveReader(archive.NewReader(failingStorage{FileStorage: env.storage, t: t}))

	_, err := svc.ListResults(t.Context(), env.org.Slug,
		env.rawListOpts(hoursAgo(24*40), hoursAgo(24*7), 10))
	r.ErrorIs(err, ErrWindowTooLong, "a 33 day window is refused")

	from := hoursAgo(24 * 20)
	env.addHourRollup(t, from.Truncate(time.Hour), archive.MaxResults+1)

	_, err = svc.ListResults(t.Context(), env.org.Slug, env.rawListOpts(from.Add(-time.Hour), from.Add(2*time.Hour), 10))

	var tooMany *TooManyResultsError

	r.ErrorAs(err, &tooMany)
	r.Equal(archive.MaxResults+1, tooMany.Count)
	r.Equal(archive.MaxResults, tooMany.Limit)
}

func TestListResults_TwoChecksOrArchiveOffIsClamped(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newArchiveEnv(t)
	at := hoursAgo(24 * 20)
	env.archiveRaw(t, env.org.UID, env.check.UID, at)

	other := newBareCheck(t.Context(), env.db, r, env.org.UID, "second-check")
	opts := env.rawListOpts(at.Add(-time.Hour), at.Add(time.Hour), 10)

	off, err := env.service(false).ListResults(t.Context(), env.org.Slug, opts)
	r.NoError(err)
	r.True(off.Window.Clamped)
	r.Empty(off.Window.Source)
	r.Empty(off.Data)

	opts.Checks = []string{env.check.UID, other.UID}
	two, err := env.service(true).ListResults(t.Context(), env.org.Slug, opts)
	r.NoError(err)
	r.True(two.Window.Clamped)
	r.Empty(two.Window.Source)
	r.Empty(two.Data)
}

func TestConvertResultToResponse_ArchivedFlag(t *testing.T) {
	t.Parallel()

	svc := &Service{}
	yes := true

	r := require.New(t)
	r.True(*svc.convertResultToResponse(&models.Result{Archived: &yes}, nil).Archived)
	r.Nil(svc.convertResultToResponse(&models.Result{}, nil).Archived)
}
