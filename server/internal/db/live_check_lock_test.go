package db_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// portLiveCheckLockPG is distinct from every other embedded-Postgres port in
// the repo.
const portLiveCheckLockPG = 15687

// errNothingCreated reports an open on a live check that wrote nothing.
var errNothingCreated = errors.New("the open on a live check created nothing")

// blockedFor is how long a writer must stay blocked to count as waiting on
// the other one's lock.
const blockedFor = 300 * time.Millisecond

// TestLiveCheckLock_SQLite pins spec 2026-12-03-02 on SQLite, where the single
// connection serializes writers: the scenarios run in sequence.
//
//nolint:tparallel // the subtests share query hooks on one DB; they run in sequence
func TestLiveCheckLock_SQLite(t *testing.T) {
	t.Parallel()

	svc, err := sqlite.New(t.Context(), sqlite.Config{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })
	require.NoError(t, svc.Initialize(t.Context()))

	testLiveCheckLock(t, svc, svc.DB(), filepath.Join("sqlite", "migrations"))
}

// TestLiveCheckLock_Postgres is the Postgres twin, plus the deterministic
// races: each writer is paused while it holds its lock, and the other one
// must wait for it.
//
//nolint:paralleltest,tparallel // the races pause writers holding pool connections; they run in sequence
func TestLiveCheckLock_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()

	svc, err := postgres.New(ctx, &postgres.Config{
		Embedded: true,
		Port:     portLiveCheckLockPG,
		RunMode:  "test",
	})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = svc.Close() })

	if initErr := svc.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	testLiveCheckLock(t, svc, svc.DB(), filepath.Join("postgres", "migrations"))

	t.Run("OpenWaitsForAnUncommittedDelete", func(t *testing.T) {
		testOpenWaitsForDelete(t, svc, svc.DB())
	})

	t.Run("DeleteWaitsForAnUncommittedOpen", func(t *testing.T) {
		testDeleteWaitsForOpen(t, svc, svc.DB())
	})

	t.Run("NumberCollisionInsideTheLockRetries", func(t *testing.T) {
		testLockedNumberCollision(t, svc, svc.DB())
	})
}

func testLiveCheckLock(t *testing.T, svc db.Service, bunDB *bun.DB, migrationsDir string) {
	t.Helper()

	t.Run("OpenOnLiveCheck", func(t *testing.T) {
		r := require.New(t)
		ctx := t.Context()
		orgUID, checkUID := seedIncidentOrg(ctx, t, svc, "lock-live")

		inc := models.NewIncident(orgUID, checkUID, time.Now(), "down")
		created, err := svc.CreateIncidentOnLiveCheck(ctx, inc)
		r.NoError(err)
		r.True(created)
		r.Positive(inc.Number, "the incident got its per-org number")

		got, err := svc.FindActiveIncidentByCheckUID(ctx, checkUID)
		r.NoError(err)
		r.Equal(inc.UID, got.UID)
	})

	t.Run("DeleteThenOpenOpensNothing", func(t *testing.T) {
		r := require.New(t)
		ctx := t.Context()
		orgUID, checkUID := seedIncidentOrg(ctx, t, svc, "lock-deleted")

		r.NoError(svc.DeleteCheck(ctx, checkUID))

		created, err := svc.CreateIncidentOnLiveCheck(ctx, models.NewIncident(orgUID, checkUID, time.Now(), "down"))
		r.NoError(err)
		r.False(created, "no incident on a deleted check")
		r.Zero(countCheckIncidents(t, bunDB, checkUID))
	})

	t.Run("OpenOnMissingCheckOpensNothing", func(t *testing.T) {
		r := require.New(t)
		ctx := t.Context()
		orgUID, _ := seedIncidentOrg(ctx, t, svc, "lock-missing")

		created, err := svc.CreateIncidentOnLiveCheck(ctx,
			models.NewIncident(orgUID, uuid.NewString(), time.Now(), "down"))
		r.NoError(err)
		r.False(created)
	})

	t.Run("OpenThenDeleteResolves", func(t *testing.T) {
		r := require.New(t)
		ctx := t.Context()
		orgUID, checkUID := seedIncidentOrg(ctx, t, svc, "lock-then-delete")

		inc := models.NewIncident(orgUID, checkUID, time.Now(), "down")
		created, err := svc.CreateIncidentOnLiveCheck(ctx, inc)
		r.NoError(err)
		r.True(created)

		r.NoError(svc.DeleteCheck(ctx, checkUID))
		requireCheckDeletedResolution(t, svc, orgUID, inc.UID)
	})

	t.Run("LockReadFailureIsAnError", func(t *testing.T) {
		r := require.New(t)
		ctx := t.Context()
		orgUID, checkUID := seedIncidentOrg(ctx, t, svc, "lock-read-fails")

		bunDB.AddQueryHook(&cancelLockRead{checkUID: checkUID})

		created, err := svc.CreateIncidentOnLiveCheck(ctx, models.NewIncident(orgUID, checkUID, time.Now(), "down"))
		r.Error(err)
		r.False(created)
		r.Zero(countCheckIncidents(t, bunDB, checkUID))
	})

	t.Run("Reopen", func(t *testing.T) {
		testLockedReopen(t, svc)
	})

	t.Run("CheckDeletedIsNeverAReopenCandidate", func(t *testing.T) {
		testCheckDeletedNotReopenCandidate(t, svc)
	})

	t.Run("Migration049CollapsedByDefaultRoundTrip", func(t *testing.T) {
		testMigration049CollapsedRoundTrip(t, bunDB, migrationsDir)
	})

	t.Run("Migration050SectionSettingsRoundTrip", func(t *testing.T) {
		testMigration050SectionSettings(t, svc, bunDB, migrationsDir)
	})

	t.Run("SectionSettingsPatchParity", func(t *testing.T) {
		testSectionSettingsPatch(t, svc)
	})

	t.Run("Migration049ResolvesOrphans", func(t *testing.T) {
		testMigration049(t, svc, bunDB, migrationsDir)
	})
}

// testLockedReopen: a reopen lands on a live check, never on a deleted one.
func testLockedReopen(t *testing.T, svc db.Service) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()
	orgUID, checkUID := seedIncidentOrg(ctx, t, svc, "lock-reopen")

	inc := models.NewIncident(orgUID, checkUID, time.Now().Add(-time.Hour), "down")
	r.NoError(svc.CreateIncident(ctx, inc))
	resolveAuto(t, svc, inc.UID)

	active := models.IncidentStateActive
	reopen := &models.IncidentUpdate{State: &active, ClearResolvedAt: true}

	reopened, err := svc.ReopenIncidentOnLiveCheck(ctx, checkUID, inc.UID, reopen)
	r.NoError(err)
	r.True(reopened)

	got, err := svc.GetIncident(ctx, orgUID, inc.UID)
	r.NoError(err)
	r.Equal(models.IncidentStateActive, got.State)

	resolveAuto(t, svc, inc.UID)
	r.NoError(svc.DeleteCheck(ctx, checkUID))

	reopened, err = svc.ReopenIncidentOnLiveCheck(ctx, checkUID, inc.UID, reopen)
	r.NoError(err)
	r.False(reopened, "no reopen on a deleted check")

	got, err = svc.GetIncident(ctx, orgUID, inc.UID)
	r.NoError(err)
	r.Equal(models.IncidentStateResolved, got.State)
}

// testCheckDeletedNotReopenCandidate: the incident DeleteCheck closed is never
// handed to the reopen path, however recent its resolution.
func testCheckDeletedNotReopenCandidate(t *testing.T, svc db.Service) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()
	orgUID, checkUID := seedIncidentOrg(ctx, t, svc, "lock-candidate")
	since := time.Now().Add(-time.Hour)

	inc := models.NewIncident(orgUID, checkUID, time.Now().Add(-10*time.Minute), "down")
	r.NoError(svc.CreateIncident(ctx, inc))
	resolveAuto(t, svc, inc.UID)

	found, err := svc.FindRecentlyResolvedIncidentByCheckUID(ctx, checkUID, since)
	r.NoError(err, "positive control: an auto-resolved incident is a candidate")
	r.Equal(inc.UID, found.UID)

	checkDeleted := models.ResolutionTypeCheckDeleted
	r.NoError(svc.UpdateIncident(ctx, inc.UID, &models.IncidentUpdate{ResolutionType: &checkDeleted}))

	_, err = svc.FindRecentlyResolvedIncidentByCheckUID(ctx, checkUID, since)
	r.ErrorIs(err, sql.ErrNoRows, "a check_deleted incident is never reopened")
}

// testMigration049 seeds the orphans the race left (an active incident on a
// soft-deleted check) and runs the 049 backfill on them.
func testMigration049(t *testing.T, svc db.Service, bunDB *bun.DB, migrationsDir string) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()
	orgUID, goneUID := seedIncidentOrg(ctx, t, svc, "lock-migration")

	live := models.NewCheck(orgUID, "lock-migration-live", "http")
	r.NoError(svc.CreateCheck(ctx, live))

	deletedAt := time.Now().Add(-30 * time.Minute).UTC().Truncate(time.Second)

	// Opened before the delete, missed by it (the pre-fix race).
	before := models.NewIncident(orgUID, goneUID, deletedAt.Add(-time.Hour), "before")
	r.NoError(svc.CreateIncident(ctx, before))
	// Its result period started after the delete: resolved when it started.
	after := models.NewIncident(orgUID, goneUID, deletedAt.Add(time.Minute), "after")
	r.NoError(svc.CreateIncident(ctx, after))
	untouched := models.NewIncident(orgUID, live.UID, deletedAt.Add(-time.Hour), "live")
	r.NoError(svc.CreateIncident(ctx, untouched))

	_, err := bunDB.NewUpdate().
		Model((*models.Check)(nil)).
		Set("deleted_at = ?", deletedAt).
		Where("uid = ?", goneUID).
		Exec(ctx)
	r.NoError(err)

	content, err := os.ReadFile(filepath.Join(migrationsDir, "049_v0_63_0.tx.up.sql"))
	r.NoError(err)
	// Only the backfill section: the DDL sections after it (add column has no
	// "if not exists" on SQLite) already ran with the schema and are not
	// re-runnable.
	backfill, _, _ := strings.Cut(string(content), "-- SECTION: publication-component-impacts (spec")
	_, err = bunDB.ExecContext(ctx, backfill)
	r.NoError(err)

	got := requireCheckDeletedResolution(t, svc, orgUID, before.UID)
	r.True(got.ResolvedAt.Equal(deletedAt), "resolved as of the check's deletion, got %s", got.ResolvedAt)

	got = requireCheckDeletedResolution(t, svc, orgUID, after.UID)
	r.True(got.ResolvedAt.Equal(after.StartedAt), "never resolved before it started, got %s", got.ResolvedAt)

	got, err = svc.GetIncident(ctx, orgUID, untouched.UID)
	r.NoError(err)
	r.Equal(models.IncidentStateActive, got.State, "an incident on a live check is untouched")
	r.Nil(got.ResolutionType)

	down, err := os.ReadFile(filepath.Join(migrationsDir, "049_v0_63_0.tx.down.sql"))
	r.NoError(err)
	_, err = bunDB.ExecContext(ctx, string(down))
	r.NoError(err, "the rollback is a no-op that still runs")
}

// collapsedColumnDefault returns the default of status_page_sections.
// collapsed_by_default, and whether the column exists.
func collapsedColumnDefault(t *testing.T, bunDB *bun.DB, migrationsDir string) (string, bool) {
	t.Helper()

	query := `select column_default from information_schema.columns
		where table_name = 'status_page_sections' and column_name = 'collapsed_by_default'`
	if strings.HasPrefix(migrationsDir, "sqlite") {
		query = `select coalesce(dflt_value, '') from pragma_table_info('status_page_sections')
			where name = 'collapsed_by_default'`
	}

	var dflt string

	err := bunDB.QueryRowContext(t.Context(), query).Scan(&dflt)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false
	}

	require.NoError(t, err)

	return dflt, true
}

// testMigration049CollapsedRoundTrip runs the section-collapsed-by-default
// section down then up again: the column goes away and comes back, false by
// default.
func testMigration049CollapsedRoundTrip(t *testing.T, bunDB *bun.DB, migrationsDir string) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	section := func(file string) string {
		content, err := os.ReadFile(filepath.Join(migrationsDir, file))
		r.NoError(err)

		_, rest, found := strings.Cut(string(content), "\n-- SECTION: section-collapsed-by-default")
		r.True(found, "%s has the section", file)

		return "-- " + rest
	}

	dflt, exists := collapsedColumnDefault(t, bunDB, migrationsDir)
	r.True(exists, "up: the column exists")
	r.Equal("false", dflt, "up: defaults to false")

	_, err := bunDB.ExecContext(ctx, section("049_v0_63_0.tx.down.sql"))
	r.NoError(err)

	_, exists = collapsedColumnDefault(t, bunDB, migrationsDir)
	r.False(exists, "down: the column is gone")

	_, err = bunDB.ExecContext(ctx, section("049_v0_63_0.tx.up.sql"))
	r.NoError(err)

	dflt, exists = collapsedColumnDefault(t, bunDB, migrationsDir)
	r.True(exists, "up again: the column is back")
	r.Equal("false", dflt)
}

// testOpenWaitsForDelete pauses DeleteCheck after its UPDATE checks (the row
// lock is held, nothing committed): the open must wait, then see the delete
// and write nothing. A read-then-insert guard opens an active incident here.
func testOpenWaitsForDelete(t *testing.T, svc db.Service, bunDB *bun.DB) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()
	orgUID, checkUID := seedIncidentOrg(ctx, t, svc, "race-delete-first")

	pause := newPauseHook(`UPDATE "incidents"`, checkUID)
	bunDB.AddQueryHook(pause)

	deleted := make(chan error, 1)
	go func() { deleted <- svc.DeleteCheck(ctx, checkUID) }()
	pause.waitReached(t)

	type outcome struct {
		created bool
		err     error
	}

	opened := make(chan outcome, 1)
	go func() {
		created, err := svc.CreateIncidentOnLiveCheck(ctx, models.NewIncident(orgUID, checkUID, time.Now(), "down"))
		opened <- outcome{created, err}
	}()

	select {
	case <-opened:
		r.Fail("the open must wait for the uncommitted delete")
	case <-time.After(blockedFor):
	}

	pause.release()
	r.NoError(receive(t, deleted))

	got := receive(t, opened)
	r.NoError(got.err)
	r.False(got.created, "the open sees the committed delete")
	r.Zero(countCheckIncidents(t, bunDB, checkUID), "no incident on the deleted check")
}

// testDeleteWaitsForOpen pauses the open right before its INSERT, with the
// check row locked: the delete must wait, then resolve the new incident.
func testDeleteWaitsForOpen(t *testing.T, svc db.Service, bunDB *bun.DB) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()
	orgUID, checkUID := seedIncidentOrg(ctx, t, svc, "race-open-first")

	pause := newPauseHook(`INSERT INTO "incidents"`, checkUID)
	bunDB.AddQueryHook(pause)

	inc := models.NewIncident(orgUID, checkUID, time.Now(), "down")
	opened := make(chan error, 1)
	go func() {
		created, err := svc.CreateIncidentOnLiveCheck(ctx, inc)
		if err == nil && !created {
			err = errNothingCreated
		}
		opened <- err
	}()
	pause.waitReached(t)

	deleted := make(chan error, 1)
	go func() { deleted <- svc.DeleteCheck(ctx, checkUID) }()

	select {
	case err := <-deleted:
		r.Fail("the delete must wait for the uncommitted open", "it returned %v", err)
	case <-time.After(blockedFor):
	}

	pause.release()
	r.NoError(receive(t, opened))
	r.NoError(receive(t, deleted))

	requireCheckDeletedResolution(t, svc, orgUID, inc.UID)
}

// testLockedNumberCollision: a competing creation takes the number the locked
// open is about to insert. PostgreSQL aborts a transaction on a unique
// violation, so the retry only works if the attempt ran under a savepoint.
func testLockedNumberCollision(t *testing.T, svc db.Service, bunDB *bun.DB) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()
	orgUID, checkUID := seedIncidentOrg(ctx, t, svc, "race-number")

	rival := models.NewIncident(orgUID, checkUID, time.Now(), "rival")
	bunDB.AddQueryHook(&stealNumber{bunDB: bunDB, checkUID: checkUID, rival: rival})

	inc := models.NewIncident(orgUID, checkUID, time.Now(), "down")
	created, err := svc.CreateIncidentOnLiveCheck(ctx, inc)
	r.NoError(err)
	r.True(created)
	r.Equal(int64(1), rival.Number, "the rival took the first number")
	r.Equal(int64(2), inc.Number, "the open retried on the next one")
	r.Equal(2, countCheckIncidents(t, bunDB, checkUID))
}

func resolveAuto(t *testing.T, svc db.Service, incidentUID string) {
	t.Helper()

	resolved := models.IncidentStateResolved
	now := time.Now()
	auto := models.ResolutionTypeAuto
	require.NoError(t, svc.UpdateIncident(t.Context(), incidentUID, &models.IncidentUpdate{
		State: &resolved, ResolvedAt: &now, ResolutionType: &auto,
	}))
}

func requireCheckDeletedResolution(t *testing.T, svc db.Service, orgUID, incidentUID string) *models.Incident {
	t.Helper()

	r := require.New(t)

	got, err := svc.GetIncident(t.Context(), orgUID, incidentUID)
	r.NoError(err)
	r.Equal(models.IncidentStateResolved, got.State)
	r.NotNil(got.ResolutionType)
	r.Equal(models.ResolutionTypeCheckDeleted, *got.ResolutionType)
	r.NotNil(got.ResolvedAt)

	return got
}

func countCheckIncidents(t *testing.T, bunDB *bun.DB, checkUID string) int {
	t.Helper()

	count, err := bunDB.NewSelect().
		Model((*models.Incident)(nil)).
		Where("check_uid = ?", checkUID).
		Count(t.Context())
	require.NoError(t, err)

	return count
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()

	select {
	case v := <-ch:
		return v
	case <-time.After(10 * time.Second):
		require.FailNow(t, "timed out waiting for a writer")

		var zero T

		return zero
	}
}

// pauseHook blocks the first query matching every fragment until released.
type pauseHook struct {
	fragments []string
	armed     atomic.Bool
	reached   chan struct{}
	released  chan struct{}
}

func newPauseHook(fragments ...string) *pauseHook {
	h := &pauseHook{fragments: fragments, reached: make(chan struct{}), released: make(chan struct{})}
	h.armed.Store(true)

	return h
}

func (h *pauseHook) BeforeQuery(ctx context.Context, event *bun.QueryEvent) context.Context {
	if !matchesAll(event.Query, h.fragments) || !h.armed.CompareAndSwap(true, false) {
		return ctx
	}

	close(h.reached)
	<-h.released

	return ctx
}

func (h *pauseHook) AfterQuery(context.Context, *bun.QueryEvent) {}

func (h *pauseHook) waitReached(t *testing.T) {
	t.Helper()

	select {
	case <-h.reached:
	case <-time.After(10 * time.Second):
		require.FailNow(t, "the paused query was never issued", h.fragments)
	}
}

func (h *pauseHook) release() { close(h.released) }

// cancelLockRead fails the live-check read of one check.
type cancelLockRead struct {
	checkUID string
}

func (h *cancelLockRead) BeforeQuery(ctx context.Context, event *bun.QueryEvent) context.Context {
	if !matchesAll(event.Query, []string{`SELECT 1 FROM "checks"`, h.checkUID}) {
		return ctx
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()

	return canceled
}

func (h *cancelLockRead) AfterQuery(context.Context, *bun.QueryEvent) {}

// stealNumber inserts a rival incident, through the pool, right before the
// locked open's first INSERT: the rival claims the number the open just read.
type stealNumber struct {
	bunDB    *bun.DB
	checkUID string
	rival    *models.Incident
	done     atomic.Bool
}

func (h *stealNumber) BeforeQuery(ctx context.Context, event *bun.QueryEvent) context.Context {
	if !matchesAll(event.Query, []string{`INSERT INTO "incidents"`, h.checkUID, "'down'"}) ||
		!h.done.CompareAndSwap(false, true) {
		return ctx
	}

	h.rival.Number = 1
	if _, err := h.bunDB.NewInsert().Model(h.rival).Exec(context.WithoutCancel(ctx)); err != nil {
		panic(err)
	}

	return ctx
}

func (h *stealNumber) AfterQuery(context.Context, *bun.QueryEvent) {}

func matchesAll(query string, fragments []string) bool {
	for _, fragment := range fragments {
		if !strings.Contains(query, fragment) {
			return false
		}
	}

	return true
}

// seedSection creates an org, a page and a section with the given settings.
func seedSection(
	t *testing.T, svc db.Service, name string, settings models.StatusPageSectionSettings,
) (string, *models.StatusPageSection) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()
	orgUID, _ := seedIncidentOrg(ctx, t, svc, name)

	page := models.NewStatusPage(orgUID, "Acme "+name, name)
	r.NoError(svc.CreateStatusPage(ctx, page))

	section := models.NewStatusPageSection(page.UID, "Core", "core", 0)
	section.Settings = settings
	r.NoError(svc.CreateStatusPageSection(ctx, section))

	return page.UID, section
}

// testMigration050SectionSettings runs the section-settings section down then
// up: the column goes away and comes back as '{}', so an existing row decodes
// to the default of one column.
func testMigration050SectionSettings(t *testing.T, svc db.Service, bunDB *bun.DB, migrationsDir string) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()
	pageUID, section := seedSection(t, svc, "mig-050", models.StatusPageSectionSettings{})

	run := func(file string) {
		content, err := os.ReadFile(filepath.Join(migrationsDir, file))
		r.NoError(err)

		_, rest, found := strings.Cut(string(content), "\n-- SECTION: section-settings")
		r.True(found, "%s has the section", file)

		_, err = bunDB.ExecContext(ctx, "-- "+rest)
		r.NoError(err)
	}

	hasColumn := func() bool {
		query := `select count(*) from information_schema.columns
			where table_name = 'status_page_sections' and column_name = 'settings'`
		if strings.HasPrefix(migrationsDir, "sqlite") {
			query = `select count(*) from pragma_table_info('status_page_sections') where name = 'settings'`
		}

		var count int

		r.NoError(bunDB.QueryRowContext(ctx, query).Scan(&count))

		return count == 1
	}

	r.True(hasColumn(), "up: the column exists")

	run("050_v0_64_0.tx.down.sql")
	r.False(hasColumn(), "down: the column is gone")

	run("050_v0_64_0.tx.up.sql")
	r.True(hasColumn(), "up again: the column is back")

	got, err := svc.GetStatusPageSection(ctx, pageUID, section.UID)
	r.NoError(err)
	r.Nil(got.Settings.Columns, "an existing row defaults to {}")
	r.Equal(1, got.Settings.EffectiveColumns())
}

// testSectionSettingsPatch: a settings patch decodes the same on both
// dialects, and a patch that leaves columns unset never clears the value.
func testSectionSettingsPatch(t *testing.T, svc db.Service) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()
	three, two := 3, 2
	pageUID, section := seedSection(t, svc, "patch-parity", models.StatusPageSectionSettings{Columns: &three})

	read := func() int {
		got, err := svc.GetStatusPageSection(ctx, pageUID, section.UID)
		r.NoError(err)

		return got.Settings.EffectiveColumns()
	}

	r.Equal(3, read(), "created with 3")

	collapsed := true
	r.NoError(svc.UpdateStatusPageSection(ctx, section.UID, &models.StatusPageSectionUpdate{
		Settings: &models.StatusPageSectionSettings{}, CollapsedByDefault: &collapsed,
	}))
	r.Equal(3, read(), "an empty patch keeps the value")

	r.NoError(svc.UpdateStatusPageSection(ctx, section.UID, &models.StatusPageSectionUpdate{
		Settings: &models.StatusPageSectionSettings{Columns: &two},
	}))
	r.Equal(2, read(), "the patch sets it")
}
