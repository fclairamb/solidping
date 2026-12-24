package checkjobsvc_test

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/testsupport"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

// leaseBy is a lease that names only its worker, like one of an older agent.
func leaseBy(jobUID, workerUID string) checkjobsvc.Lease {
	return checkjobsvc.Lease{JobUID: jobUID, WorkerUID: workerUID}
}

// A run that outlives its lease must not end the lease of the newer run of the
// same worker (fclairamb/solidping-business#236).
func TestLateReleaseKeepsTheNewerLease(t *testing.T) {
	t.Parallel()

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	t.Cleanup(func() { _ = dbSvc.Close() })
	require.NoError(t, dbSvc.Initialize(t.Context()))

	testLateReleaseKeepsTheNewerLease(t, dbSvc)
}

func TestLateReleaseKeepsTheNewerLease_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	dbSvc, err := postgres.New(t.Context(), &postgres.Config{Embedded: true, Port: 15477, RunMode: "test"})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = dbSvc.Close() })

	if initErr := dbSvc.Initialize(t.Context()); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	testLateReleaseKeepsTheNewerLease(t, dbSvc)
}

func testLateReleaseKeepsTheNewerLease(t *testing.T, dbSvc db.Service) {
	t.Helper()

	ctx := t.Context()
	svc := checkjobsvc.NewService(dbSvc.DB())

	org := models.NewOrganization("acme", "Acme")
	require.NoError(t, dbSvc.CreateOrganization(ctx, org))

	worker, err := dbSvc.RegisterOrUpdateWorker(ctx, models.NewWorker("late-worker", "Late worker"))
	require.NoError(t, err)

	next := time.Now().Add(-time.Millisecond)
	releases := map[string]func(ctx context.Context, lease checkjobsvc.Lease) error{
		"plain": func(ctx context.Context, lease checkjobsvc.Lease) error {
			return svc.ReleaseLease(ctx, lease, next)
		},
		"scheduling-state": func(ctx context.Context, lease checkjobsvc.Lease) error {
			return svc.ReleaseLeaseWithSchedulingState(ctx, lease, next, 1, 1, next, 0)
		},
		"rate-limited": func(ctx context.Context, lease checkjobsvc.Lease) error {
			return svc.DeferLeaseRateLimited(ctx, lease, next)
		},
	}

	// One at a time: the claims of one worker would take the job of another case.
	for name, release := range releases {
		func() {
			t.Log("release kind: " + name)

			r := require.New(t)

			check := models.NewCheck(org.UID, "late-"+name, "sleep")
			check.Enabled = false // no materialized job beside the one below
			r.NoError(dbSvc.CreateCheck(ctx, check))

			due := time.Now().Add(-time.Second)
			job := models.NewCheckJob(org.UID, check.UID, timeutils.Duration(time.Minute))
			job.Type = "sleep"
			job.ScheduledAt = &due
			job.EffectiveScheduledAt = &due
			r.NoError(dbSvc.CreateCheckJob(ctx, job))

			claim := func() *models.CheckJob {
				jobs, _, claimErr := svc.ClaimJobs(ctx, worker.UID, nil, 10, 10, 0)
				r.NoError(claimErr)

				return claimedJob(jobs, job.UID)
			}
			row := func() *models.CheckJob {
				current, getErr := dbSvc.GetCheckJobByUID(ctx, job.UID)
				r.NoError(getErr)

				return current
			}

			first := claim()
			r.NotNil(first)

			// The first lease expires, and a "Capture now" lands before the
			// same worker claims the job again.
			_, err := dbSvc.DB().NewUpdate().
				Model((*models.CheckJob)(nil)).
				Set("lease_expires_at = ?", time.Now().Add(-time.Second)).
				Set("capture_requested_at = ?", time.Now()).
				Where("uid = ?", job.UID).
				Exec(ctx)
			r.NoError(err)

			second := claim()
			r.NotNil(second)

			before := row()

			// The late run changes nothing on the job.
			late := checkjobsvc.LeaseOf(first, worker.UID)
			r.ErrorIs(release(ctx, late), checkjobsvc.ErrJobReclaimedBySelf)
			r.ErrorIs(release(ctx, late), checkjobsvc.ErrJobClaimedByAnother)
			r.NoError(svc.SetStickyWorker(ctx, late, &worker.UID))
			r.Equal(before, row())
			r.NotNil(before.CaptureClaimedAt)
			r.Nil(claim(), "the newer run still holds the job")

			// The newer run ends its own lease, and the job can run again.
			r.NoError(release(ctx, checkjobsvc.LeaseOf(second, worker.UID)))
			r.Nil(row().LeaseToken)
			r.NotNil(claim())
		}()
	}
}

// The advice to raise the margin is given only when the lease really expired.
func TestObserveReleaseMarginAdvice(t *testing.T) {
	t.Parallel()

	logged := func(expiresIn time.Duration, err error) string {
		claimedAt := time.Now().Add(-time.Minute)
		expiresAt := time.Now().Add(expiresIn)
		logs := &bytes.Buffer{}
		checkjobsvc.ObserveRelease(t.Context(), slog.New(slog.NewTextHandler(logs, nil)),
			&models.CheckJob{UID: "job-1", ClaimedAt: &claimedAt, LeaseExpiresAt: &expiresAt},
			"margin-advice", err)

		return logs.String()
	}

	expired := logged(-time.Second, checkjobsvc.ErrJobReclaimedBySelf)
	require.Contains(t, expired, "Check lease lost")
	require.Contains(t, expired, "SP_CHECKERS_LEASE_MARGIN")
	require.Contains(t, expired, "same_worker=true")

	valid := logged(time.Minute, checkjobsvc.ErrJobClaimedByAnother)
	require.Contains(t, valid, "Check lease lost")
	require.NotContains(t, valid, "SP_CHECKERS_LEASE_MARGIN")
	require.Contains(t, valid, "same_worker=false")
}
