package backend_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/incidents"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/testsupport"
	"github.com/fclairamb/solidping/server/internal/utils/clock"
)

var errInjected = errors.New("injected failure")

// healthyDB watches the one-transaction save, turns it off, or makes it fail
// after its writes.
type healthyDB struct {
	db.Service
	disabled  bool
	failAfter bool
	saved     atomic.Int64
}

func (h *healthyDB) SaveHealthyResult(
	ctx context.Context, result *models.Result, resultAt time.Time,
	finish func(ctx context.Context, tx bun.IDB, state *models.CheckLiveState) error,
) (*models.CheckLiveState, error) {
	if h.disabled {
		return nil, nil //nolint:nilnil // the documented "not the healthy case" answer
	}

	state, err := h.Service.SaveHealthyResult(ctx, result, resultAt,
		func(ctx context.Context, tx bun.IDB, state *models.CheckLiveState) error {
			if err := finish(ctx, tx, state); err != nil {
				return err
			}

			if h.failAfter {
				return errInjected
			}

			return nil
		})
	if state != nil && err == nil {
		h.saved.Add(1)
	}

	return state, err
}

func newHealthyBackend(t *testing.T, svc *healthyDB) *backend.DirectBackend {
	t.Helper()

	events := notifier.NewLocalEventNotifier()
	t.Cleanup(func() { _ = events.Close() })

	return backend.NewDirectBackend(
		svc, checkjobsvc.NewService(svc.DB()), incidents.NewService(svc, nil, clock.Real{}, nil), events, nil,
	)
}

func setCheck(ctx context.Context, t *testing.T, svc db.Service, checkUID, set string, args ...any) {
	t.Helper()

	_, err := svc.DB().NewUpdate().Model((*models.Check)(nil)).
		Set(set, args...).Where("uid = ?", checkUID).Exec(ctx)
	require.NoError(t, err)
}

func openIncident(ctx context.Context, t *testing.T, svc db.Service, check *models.Check) {
	t.Helper()

	incident := models.NewIncident(check.OrganizationUID, check.UID, time.Now().Add(-time.Hour), "down")
	require.NoError(t, svc.CreateIncident(ctx, incident))
}

// healthyCase is one state of a check when a result comes in. prepare runs
// before the claim, so the worker's copy knows about it; race runs after, so it
// does not.
type healthyCase struct {
	name     string
	prepare  func(ctx context.Context, t *testing.T, svc db.Service, check *models.Check)
	race     func(ctx context.Context, t *testing.T, svc db.Service, check *models.Check)
	status   models.ResultStatus
	sched    bool
	wantFast bool
	wantErr  error
}

func healthyCases() []healthyCase {
	type hook = func(ctx context.Context, t *testing.T, svc db.Service, check *models.Check)

	set := func(set string, args ...any) hook {
		return func(ctx context.Context, t *testing.T, svc db.Service, check *models.Check) {
			t.Helper()
			setCheck(ctx, t, svc, check.UID, set, args...)
		}
	}

	hourAgo := time.Now().Add(-time.Hour).UTC().Truncate(time.Millisecond)
	inOneHour := hourAgo.Add(2 * time.Hour)
	up := models.ResultStatusUp

	return []healthyCase{
		{name: "up stays up", status: up, wantFast: true},
		{name: "with a scheduling state", status: up, sched: true, wantFast: true},
		{name: "sample that works", prepare: set("sample_state = ?", models.SampleStateOK), status: up, wantFast: true},
		{name: "old recovery clock", prepare: set("first_success_since_failure_at = ?", hourAgo), status: up, wantFast: true},
		{name: "newer result stored", race: set("last_result_at = ?", inOneHour), status: up, wantFast: true},

		{name: "failure", status: models.ResultStatusDown},
		{name: "timeout", status: models.ResultStatusTimeout},
		{name: "warning", status: models.ResultStatusWarning},
		{name: "first result", prepare: set("status = ?", models.CheckStatusCreated), status: up},
		{name: "back up", prepare: set("status = ?", models.CheckStatusValidating), status: up},
		{name: "failure being confirmed", race: set("first_failure_at = ?", hourAgo), status: up},
		{name: "went down since the claim", race: set("status = ?", models.CheckStatusDown), status: up},
		{name: "went stale since the claim", race: set("status = ?", models.CheckStatusStale), status: up},
		{name: "pending sample", race: set("sample_state = ?", models.SampleStatePending), status: up},
		{name: "paused sample", race: set("sample_state = ?", models.SampleStateUnavailable), status: up},
		{name: "incident recovering", race: openIncident, status: up},
		{name: "two regions since the claim", status: up, race: func(
			ctx context.Context, t *testing.T, svc db.Service, check *models.Check,
		) {
			t.Helper()

			regions := []string{"eu-1", "eu-2"}
			check.Regions = regions
			_, err := svc.DB().NewUpdate().Model(check).Column("regions").WherePK().Exec(ctx)
			require.NoError(t, err)
		}},
		{name: "maintenance", status: up, race: func(
			ctx context.Context, t *testing.T, svc db.Service, check *models.Check,
		) {
			t.Helper()

			window := models.NewMaintenanceWindow(check.OrganizationUID, "upgrade", hourAgo, inOneHour)
			require.NoError(t, svc.CreateMaintenanceWindow(ctx, window))
			require.NoError(t, svc.SetMaintenanceWindowChecks(ctx, window.UID, []string{check.UID}, nil))
		}},
		{name: "deleted since the claim", race: set("deleted_at = ?", hourAgo), status: up},
		{name: "job gone", status: up, race: func(
			ctx context.Context, t *testing.T, svc db.Service, check *models.Check,
		) {
			t.Helper()

			_, err := svc.DB().NewDelete().Model((*models.CheckJob)(nil)).Where("check_uid = ?", check.UID).Exec(ctx)
			require.NoError(t, err)
		}},
		{name: "lease lost", status: up, wantErr: checkjobsvc.ErrJobClaimedByAnother, race: func(
			ctx context.Context, t *testing.T, svc db.Service, check *models.Check,
		) {
			t.Helper()

			_, err := svc.DB().NewUpdate().Model((*models.CheckJob)(nil)).
				Set("lease_token = ?", "taken-by-another-run").
				Set("lease_worker_uid = ?", registerWorker(ctx, t, svc, "thief")).
				Where("check_uid = ?", check.UID).Exec(ctx)
			require.NoError(t, err)
		}},
	}
}

// outcome is everything a submitted result may change, without the UIDs and
// the wall-clock values that differ between two runs.
type outcome struct {
	Status                models.CheckStatus
	Streak                int
	StatusChanged         bool
	FirstFailure          bool
	FirstSuccess          bool
	SampleState           string
	LastResultIsThisOne   bool
	LastResultSet         bool
	Results               int
	ResultMaintenance     bool
	RegionReadings        int
	Incidents             int
	Events                int
	JobExists             bool
	Leased                bool
	Rescheduled           bool
	EffectiveIsScheduling bool
	Cost                  float64
	Lane                  int
}

func deref(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func runHealthyCase(t *testing.T, svc *healthyDB, tc *healthyCase, slug string) outcome {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)
	dbh := svc.DB()

	be := newHealthyBackend(t, svc)
	org := newOrg(t, ctx, svc, slug)
	check := seedJob(t, ctx, svc, org, "api", publicOnly(), "")
	changedAt := time.Now().Add(-24 * time.Hour).UTC().Truncate(time.Millisecond)

	setCheck(ctx, t, svc, check.UID, "status = ?", models.CheckStatusUp)
	setCheck(ctx, t, svc, check.UID, "status_streak = ?", 4)
	setCheck(ctx, t, svc, check.UID, "status_changed_at = ?", changedAt)

	if tc.prepare != nil {
		tc.prepare(ctx, t, svc, check)
	}

	workerUID := registerWorker(ctx, t, svc, slug)
	job := claimOne(ctx, t, be, workerUID, check.UID)
	r.NotNil(job)
	r.NotNil(job.Check)

	if tc.race != nil {
		tc.race(ctx, t, svc, check)
	}

	region := "eu-1"
	next := time.Now().Add(time.Minute).UTC().Truncate(time.Millisecond)
	effective := next.Add(-time.Second)
	req := submitReq()
	req.Status = int(tc.status)
	req.Region = &region
	req.NextScheduledAt = next

	if tc.sched {
		req.Sched = &backend.SchedulingState{CostEWMAMs: 12, DelayEWMAMs: 3, EffectiveScheduledAt: effective, Lane: 1}
	}

	err := be.SubmitResult(ctx, job, workerUID, req)
	if tc.wantErr != nil {
		r.ErrorIs(err, tc.wantErr)
	} else {
		r.NoError(err)
	}

	var got outcome

	live := new(models.Check)
	r.NoError(dbh.NewSelect().Model(live).Where("uid = ?", check.UID).Scan(ctx))

	got.Status, got.Streak = live.Status, live.StatusStreak
	got.StatusChanged = live.StatusChangedAt == nil || !live.StatusChangedAt.Equal(changedAt)
	got.FirstFailure, got.FirstSuccess = live.FirstFailureAt != nil, live.FirstSuccessSinceFailureAt != nil
	got.SampleState = deref(live.SampleState)

	// The check's creation stores a result of its own, without a worker.
	var results []*models.Result
	r.NoError(dbh.NewSelect().Model(&results).
		Where("check_uid = ?", check.UID).Where("worker_uid = ?", workerUID).Scan(ctx))
	got.Results = len(results)

	if got.Results > 0 {
		r.Equal(int(tc.status), *results[0].Status)
		got.ResultMaintenance = results[0].Maintenance
		got.LastResultSet = live.LastResultAt != nil
		got.LastResultIsThisOne = got.LastResultSet &&
			live.LastResultAt.Sub(results[0].PeriodStart).Abs() < time.Millisecond
	}

	count := func(model any) int {
		n, countErr := dbh.NewSelect().Model(model).Where("check_uid = ?", check.UID).Count(ctx)
		r.NoError(countErr)

		return n
	}

	got.RegionReadings = count((*models.CheckRegionState)(nil))
	got.Incidents = count((*models.Incident)(nil))
	got.Events = count((*models.Event)(nil))

	var jobs []*models.CheckJob
	r.NoError(dbh.NewSelect().Model(&jobs).Where("check_uid = ?", check.UID).Scan(ctx))

	if len(jobs) == 1 {
		got.JobExists = true
		got.Leased = jobs[0].LeaseWorkerUID != nil
		got.Rescheduled = jobs[0].ScheduledAt != nil && jobs[0].ScheduledAt.Equal(next)
		got.EffectiveIsScheduling = jobs[0].EffectiveScheduledAt != nil && jobs[0].EffectiveScheduledAt.Equal(effective)
		got.Cost = jobs[0].CostEWMAMs
		got.Lane = int(jobs[0].Lane)
	}

	return got
}

// testHealthyResults runs every case twice, with the one-transaction save and
// without it, and requires the same outcome: the shortcut is only a cheaper way
// to write what the step-by-step path writes.
func testHealthyResults(t *testing.T, svc db.Service) {
	t.Helper()

	for i := range healthyCases() {
		tc := healthyCases()[i]

		t.Run(tc.name, func(t *testing.T) {
			r := require.New(t)
			slug := "case-" + string(rune('a'+i))

			steps := &healthyDB{Service: svc, disabled: true}
			fast := &healthyDB{Service: svc}

			want := runHealthyCase(t, steps, &tc, slug+"-steps")
			got := runHealthyCase(t, fast, &tc, slug+"-fast")

			r.Equal(want, got)
			r.Equal(1, got.Results, "the result is stored once")
			r.Equal(tc.wantFast, fast.saved.Load() == 1, "one-transaction save used")

			if tc.wantFast {
				r.Equal(5, got.Streak)
				r.False(got.Leased)
				r.True(got.Rescheduled)
			}
		})
	}

	// A transaction that fails after its writes leaves nothing behind, and the
	// step-by-step path stores the result once and frees the job.
	t.Run("transaction fails", func(t *testing.T) {
		failing := &healthyDB{Service: svc, failAfter: true}
		got := runHealthyCase(t, failing, &healthyCase{status: models.ResultStatusUp}, "tx-fails")

		require.Zero(t, failing.saved.Load())
		require.Equal(t, 1, got.Results)
		require.Equal(t, 5, got.Streak, "the streak of the rolled back write is not counted")
		require.False(t, got.Leased)
		require.True(t, got.Rescheduled)
	})
}

//nolint:tparallel // the cases share a database and claim its jobs
func TestSaveHealthyResultMatchesTheFullPath_SQLite(t *testing.T) {
	t.Parallel()

	svc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })
	require.NoError(t, svc.Initialize(t.Context()))

	testHealthyResults(t, svc)
}

//nolint:tparallel // the cases share a database and claim its jobs
func TestSaveHealthyResultMatchesTheFullPath_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	svc, err := postgres.New(t.Context(), &postgres.Config{
		Embedded: true, Port: testsupport.FreePort(t), RunMode: "test",
	})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = svc.Close() })

	if initErr := svc.Initialize(t.Context()); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	testHealthyResults(t, svc)
}
