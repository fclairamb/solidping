package results

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/archive"
	"github.com/fclairamb/solidping/server/internal/config"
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

// archiveHourAgo is hoursAgo pinned to ten minutes past the hour, so that the few
// minutes a test adds to it stay in the same archive file and hour rollup: a run at
// hh:59 used to put those rows in the next hour and fail with "result not found".
func archiveHourAgo(hours int) time.Time {
	return time.Now().UTC().Truncate(time.Hour).Add(-time.Duration(hours)*time.Hour + 10*time.Minute)
}

func TestGetResult_ArchivedRowReturnsRawWithOutput(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newArchiveEnv(t)
	at := archiveHourAgo(24 * 20)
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
	at := archiveHourAgo(24 * 20)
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

	foreign := env.archiveRaw(t, otherOrg.UID, otherCheck.UID, archiveHourAgo(24 * 20))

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
	at := archiveHourAgo(24 * 20)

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

	from := archiveHourAgo(24 * 20)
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
	at := archiveHourAgo(24 * 20)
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

var (
	errStorageDown = errors.New("storage down")
	errDBDown      = errors.New("db down")
)

// brokenStorage fails every read with errStorageDown.
type brokenStorage struct {
	filestorage.FileStorage
}

func (brokenStorage) ReadFile(context.Context, uuid.UUID, filestorage.GroupType, string,
) (io.ReadCloser, *filestorage.FileMetadata, error) {
	return nil, nil, errStorageDown
}

// stubListDB overrides ListResults of a real database.
type stubListDB struct {
	db.Service

	list func(*models.ListResultsFilter) (*models.ListResultsResponse, error)
}

func (s stubListDB) ListResults(
	_ context.Context, filter *models.ListResultsFilter,
) (*models.ListResultsResponse, error) {
	return s.list(filter)
}

// archiveRows writes rows into the hour file of at for the env's check.
func (e *archiveEnv) archiveRows(t *testing.T, at time.Time, rows ...archive.Row) {
	t.Helper()

	data, err := archive.Encode(rows)
	require.NoError(t, err)

	orgUID, err := uuid.Parse(e.org.UID)
	require.NoError(t, err)

	_, err = e.storage.WriteFile(t.Context(), orgUID, filestorage.GroupTypeArchives,
		archive.HourFileID(e.check.UID, at.Truncate(time.Hour)), bytes.NewReader(data),
		filestorage.FileMetadata{Size: int64(len(data))})
	require.NoError(t, err)
}

func (e *archiveEnv) row(uid string, at time.Time, region string) archive.Row {
	row := archive.Row{
		UID: uid, CheckUID: e.check.UID, PeriodType: models.PeriodTypeRaw, PeriodStart: at, CreatedAt: at,
		Status: sql.Null[int64]{V: int64(models.ResultStatusDown), Valid: true},
	}
	if region != "" {
		row.Region = sql.Null[string]{V: region, Valid: true}
	}

	return row
}

func TestTooManyResultsError_Message(t *testing.T) {
	t.Parallel()

	err := &TooManyResultsError{Count: 6, Limit: 5}
	require.Equal(t, "6 results in this window, the limit is 5: narrow the window", err.Error())
}

func TestCountWindowResults_PagesThroughRollups(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newArchiveEnv(t)

	const pageSize = 2000

	first := make([]*models.Result, pageSize)
	for i := range first {
		total := 1
		first[i] = &models.Result{UID: uuid.NewString(), PeriodStart: hoursAgo(i + 1), TotalChecks: &total}
	}

	first[0].TotalChecks = nil // a rollup without a counter adds nothing

	five := 5
	calls := 0

	svc := NewService(stubListDB{Service: env.db, list: func(
		f *models.ListResultsFilter,
	) (*models.ListResultsResponse, error) {
		calls++
		if calls == 1 {
			r.Nil(f.CursorUID)

			return &models.ListResultsResponse{Results: first}, nil
		}

		r.Equal(first[pageSize-1].UID, *f.CursorUID, "the second page starts after the last row of the first")

		return &models.ListResultsResponse{Results: []*models.Result{{UID: uuid.NewString(), TotalChecks: &five}}}, nil
	}}, nil)

	total, err := svc.countWindowResults(t.Context(), env.org.UID, env.check.UID, hoursAgo(48), hoursAgo(0))
	r.NoError(err)
	r.Equal(pageSize-1+5, total)
	r.Equal(2, calls)
}

func TestListResults_ArchiveDatabaseErrorsAreReturned(t *testing.T) {
	t.Parallel()

	at := archiveHourAgo(24 * 20)

	for _, tc := range []struct {
		name   string
		failOn func(*models.ListResultsFilter) bool
	}{
		{"count", func(f *models.ListResultsFilter) bool { return f.SkipBlobs }},
		{"merge", func(f *models.ListResultsFilter) bool { return !f.SkipBlobs && f.Limit == archive.MaxResults+1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			env := newArchiveEnv(t)

			svc := NewService(stubListDB{Service: env.db, list: func(
				f *models.ListResultsFilter,
			) (*models.ListResultsResponse, error) {
				if tc.failOn(f) {
					return nil, errDBDown
				}

				return &models.ListResultsResponse{}, nil
			}}, nil)
			svc.SetArchiveReader(archive.NewReader(env.storage))

			// The window reaches into the raw band so the merge query runs.
			opts := env.rawListOpts(at, time.Now().UTC().Add(-time.Hour), 10)
			opts.PeriodStartAfter = ptrTo(time.Now().UTC().Add(-24 * 20 * time.Hour))

			_, err := svc.ListResults(t.Context(), env.org.Slug, opts)
			r.ErrorIs(err, errDBDown)
		})
	}
}

func ptrTo[T any](v T) *T { return &v }

func TestListResults_ArchiveStorageErrorIsReturned(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newArchiveEnv(t)
	svc := NewService(env.db, nil)
	svc.SetArchiveReader(archive.NewReader(brokenStorage{FileStorage: env.storage}))

	at := archiveHourAgo(24 * 20)

	_, err := svc.ListResults(t.Context(), env.org.Slug, env.rawListOpts(at, at.Add(time.Hour), 10))
	r.ErrorIs(err, errStorageDown)
	r.ErrorContains(err, "read archive")
}

func TestListResults_UndecodableArchivedRowIsAnError(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newArchiveEnv(t)
	at := archiveHourAgo(24 * 20)
	bad := env.row(v7At(at), at, "")
	bad.Metrics = sql.Null[string]{V: "{not json", Valid: true}
	env.archiveRows(t, at, bad)

	opts := env.rawListOpts(at.Add(-time.Hour), at.Add(time.Hour), 10)
	_, err := env.service(true).ListResults(t.Context(), env.org.Slug, opts)
	r.ErrorContains(err, "metrics of")

	// A single result lookup treats the same row as a miss and falls back.
	_, err = env.service(true).GetResult(t.Context(), env.org.Slug, env.check.UID, bad.UID, nil)
	r.ErrorIs(err, ErrResultNotFound)
}

func TestGetResult_ArchiveStorageErrorFallsBack(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newArchiveEnv(t)
	at := archiveHourAgo(24 * 20)
	env.addHourRollup(t, at.Truncate(time.Hour), 60)

	svc := NewService(env.db, nil)
	svc.SetArchiveReader(archive.NewReader(brokenStorage{FileStorage: env.storage}))

	resp, err := svc.GetResult(t.Context(), env.org.Slug, env.check.UID, v7At(at.Add(time.Minute)), nil)
	r.NoError(err, "a broken archive never fails a single result lookup")
	r.NotNil(resp.Fallback)
}

func TestListResults_ArchiveFiltersOrderAndCheckInfo(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newArchiveEnv(t)
	at := archiveHourAgo(24 * 20)

	// Same period start: ordered by uid, newest (highest uid) first.
	lowUID, highUID, otherUID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	if lowUID > highUID {
		lowUID, highUID = highUID, lowUID
	}

	env.archiveRows(t, at,
		env.row(lowUID, at, "eu"), env.row(highUID, at, "eu"), env.row(otherUID, at.Add(time.Minute), ""))

	opts := env.rawListOpts(at.Add(-time.Hour), at.Add(time.Hour), 10)
	opts.With = []string{"checkSlug", "checkName"}

	resp, err := env.service(true).ListResults(t.Context(), env.org.Slug, opts)
	r.NoError(err)
	r.Len(resp.Data, 3)
	r.Equal(otherUID, resp.Data[0].UID, "newest period first")
	r.Equal([]string{highUID, lowUID}, []string{resp.Data[1].UID, resp.Data[2].UID})
	r.Equal(env.check.Slug, resp.Data[0].CheckSlug)

	// The region filter drops the rows without that region, then the ones of other regions.
	filter := &models.ListResultsFilter{Regions: []string{"eu"}}
	eu, none := "eu", ""
	r.True(matchesFilter(&models.Result{Region: &eu}, filter))
	r.False(matchesFilter(&models.Result{Region: &none}, filter))
	r.False(matchesFilter(&models.Result{}, filter))
}

func TestGetResult_ArchiveNeighborsStayInRegionScope(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newArchiveEnv(t)
	at := archiveHourAgo(24 * 20)

	prevEU := v7At(at)
	mid := v7At(at.Add(time.Minute))
	nextUS := v7At(at.Add(2 * time.Minute))
	nextEU := v7At(at.Add(3 * time.Minute))

	env.archiveRows(t, at,
		env.row(prevEU, at, "eu"),
		env.row(mid, at.Add(time.Minute), "eu"),
		env.row(nextUS, at.Add(2*time.Minute), "us"),
		env.row(nextEU, at.Add(3*time.Minute), "eu"),
		env.row(v7At(at.Add(4*time.Minute)), at.Add(4*time.Minute), ""),
	)

	resp, err := env.service(true).GetResult(t.Context(), env.org.Slug, env.check.UID, mid, []string{"eu"})
	r.NoError(err)
	r.Equal(prevEU, resp.PreviousUID)
	r.Equal(nextEU, resp.NextUID, "the row of another region and the one without region are skipped")
}

func TestNewService_ArchiveStorageErrorLeavesArchiveOff(t *testing.T) {
	t.Parallel()

	env := newArchiveEnv(t)
	cfg := &config.Config{}
	cfg.Archive.Enabled = true
	cfg.FileStorage.Type = "no-such-backend"

	require.Nil(t, NewService(env.db, cfg).archive)
}

func TestListResults_RecentRawWindowIsNotServedFromArchive(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newArchiveEnv(t)

	opts := env.rawListOpts(hoursAgo(2), time.Now().UTC(), 10)

	resp, err := env.service(true).ListResults(t.Context(), env.org.Slug, opts)
	r.NoError(err)
	r.NotEqual("archive", resp.Window.Source)
}
