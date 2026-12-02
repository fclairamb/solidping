package jobsvc_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

func newSQLiteJobSvc(t *testing.T) (db.Service, jobsvc.Service) {
	t.Helper()

	ctx := t.Context()
	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	return dbSvc, jobsvc.NewService(dbSvc.DB(), dbSvc, notifier.NewLocalEventNotifier(), nil)
}

func insertJob(
	ctx context.Context, t *testing.T, dbSvc db.Service, jobType string, status models.JobStatus, retryCount int,
) *models.Job {
	t.Helper()

	job := models.NewJob(nil, jobType)
	job.Status = status
	job.RetryCount = retryCount
	_, err := dbSvc.DB().NewInsert().Model(job).Exec(ctx)
	require.NoError(t, err)

	return job
}

func TestRetryPolicyFor(t *testing.T) {
	t.Parallel()

	def := jobsvc.RetryPolicyFor("webhook")
	require.Equal(t, jobsvc.MaxRetryCount, def.MaxRetries)
	require.Equal(t, 2, def.MaxRetries, "default budget: 3 attempts")

	mail := jobsvc.RetryPolicyFor("email")
	require.Equal(t, 5, mail.MaxRetries)

	var total time.Duration
	for i := range mail.MaxRetries {
		total += mail.Delay(i)
	}

	require.Equal(t, 66*time.Minute, total, "email retries span about an hour")
	require.Equal(t, 30*time.Minute, mail.Delay(10), "past the list, the last step")
}

// TestRetryJob_EmailBudget walks the email retry chain: each retry waits its
// step (±20 %) and the 6th attempt is the last.
func TestRetryJob_EmailBudget(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dbSvc, svc := newSQLiteJobSvc(t)

	steps := []time.Duration{
		1 * time.Minute, 5 * time.Minute, 15 * time.Minute, 15 * time.Minute, 30 * time.Minute,
	}

	job := insertJob(ctx, t, dbSvc, "email", models.JobStatusRunning, 0)

	for i, step := range steps {
		start := time.Now()
		clone, err := svc.RetryJob(ctx, job, 0)
		require.NoError(t, err, "retry %d", i+1)
		require.Equal(t, i+1, clone.RetryCount)

		delay := clone.ScheduledAt.Sub(start)
		require.GreaterOrEqual(t, delay, time.Duration(float64(step)*0.8)-time.Second)
		require.LessOrEqual(t, delay, time.Duration(float64(step)*1.2)+time.Second)

		job = clone
		job.Status = models.JobStatusRunning
	}

	_, err := svc.RetryJob(ctx, job, 0)
	require.ErrorIs(t, err, jobsvc.ErrMaxRetriesReached)
}

// TestRetryJob_DefaultBudget: a non-email job still ends after 3 attempts.
func TestRetryJob_DefaultBudget(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dbSvc, svc := newSQLiteJobSvc(t)

	job := insertJob(ctx, t, dbSvc, "webhook", models.JobStatusRunning, 0)

	for range 2 {
		clone, err := svc.RetryJob(ctx, job, 0)
		require.NoError(t, err)

		job = clone
	}

	_, err := svc.RetryJob(ctx, job, 0)
	require.ErrorIs(t, err, jobsvc.ErrMaxRetriesReached)
}

// TestRetryJob_Jitter: clones created in the same instant spread within ±20 %
// of the step instead of all coming back in the same second.
func TestRetryJob_Jitter(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dbSvc, svc := newSQLiteJobSvc(t)

	const count = 40

	start := time.Now()
	lowest, highest := time.Hour, time.Duration(0)

	for range count {
		job := insertJob(ctx, t, dbSvc, "webhook", models.JobStatusRunning, 0)
		clone, err := svc.RetryJob(ctx, job, 0)
		require.NoError(t, err)

		delay := clone.ScheduledAt.Sub(start)
		require.GreaterOrEqual(t, delay, 48*time.Second)
		require.LessOrEqual(t, delay, 72*time.Second+time.Second)

		lowest = min(lowest, delay)
		highest = max(highest, delay)
	}

	require.Greater(t, highest-lowest, 5*time.Second, "delays must be spread, not identical")
}

// TestReapStuckJobs_EmailBudget: the reaper reads the same per-type budget as
// the worker.
func TestReapStuckJobs_EmailBudget(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dbSvc, svc := newSQLiteJobSvc(t)

	stale := time.Now().Add(-time.Hour)
	seed := func(jobType string, retryCount int) *models.Job {
		job := models.NewJob(nil, jobType)
		job.Status = models.JobStatusRunning
		job.RetryCount = retryCount
		job.UpdatedAt = stale
		job.CreatedAt = stale
		_, err := dbSvc.DB().NewInsert().Model(job).Exec(ctx)
		require.NoError(t, err)

		return job
	}

	retried := seed("email", jobsvc.MaxRetryCount)
	failed := seed("email", jobsvc.EmailRetryPolicy.MaxRetries)
	other := seed("webhook", jobsvc.MaxRetryCount)

	res, err := svc.ReapStuckJobs(ctx, 15*time.Minute)
	require.NoError(t, err)
	require.Equal(t, 1, res.Retried)
	require.Equal(t, 2, res.Failed)

	status := func(uid string) models.JobStatus {
		var job models.Job
		require.NoError(t, dbSvc.DB().NewSelect().Model(&job).Where("uid = ?", uid).Scan(ctx))

		return job.Status
	}

	require.Equal(t, models.JobStatusRetried, status(retried.UID))
	require.Equal(t, models.JobStatusFailed, status(failed.UID))
	require.Equal(t, models.JobStatusFailed, status(other.UID))
}

// TestDeferRunningJob: a deferral moves the same row back to 'pending', due
// later, with its retry_count untouched, as many times as needed; it never
// fails the job. A row no longer running is not touched.
func TestDeferRunningJob(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dbSvc, svc := newSQLiteJobSvc(t)

	job := insertJob(ctx, t, dbSvc, "email", models.JobStatusRunning, 3)

	for range 20 {
		before := time.Now()
		require.NoError(t, svc.DeferRunningJob(ctx, job, 15*time.Second))

		var row models.Job
		require.NoError(t, dbSvc.DB().NewSelect().Model(&row).Where("uid = ?", job.UID).Scan(ctx))
		require.Equal(t, models.JobStatusPending, row.Status)
		require.Equal(t, 3, row.RetryCount)
		require.WithinDuration(t, before.Add(15*time.Second), row.ScheduledAt, 2*time.Second)

		// The worker claims it again.
		_, err := dbSvc.DB().NewUpdate().Model((*models.Job)(nil)).
			Set("status = ?", models.JobStatusRunning).Where("uid = ?", job.UID).Exec(ctx)
		require.NoError(t, err)
	}

	count, err := dbSvc.DB().NewSelect().Model((*models.Job)(nil)).Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, count, "a deferral reschedules the row, it does not clone it")

	done := insertJob(ctx, t, dbSvc, "email", models.JobStatusFailed, 0)
	require.ErrorIs(t, svc.DeferRunningJob(ctx, done, time.Second), jobsvc.ErrJobLeaseLost)
}

func TestRetryPolicyForJob(t *testing.T) {
	t.Parallel()

	notification := func(config models.JSONMap) *models.Job {
		job := models.NewJob(nil, "notification")
		job.Config = config

		return job
	}

	email := notification(models.JSONMap{"channelType": "email"})
	require.Equal(t, jobsvc.EmailRetryPolicy, jobsvc.RetryPolicyForJob(email))
	require.Equal(t, jobsvc.EmailRetryPolicy,
		jobsvc.RetryPolicyForJob(notification(models.JSONMap{"channelType": "Email"})))
	require.Equal(t, jobsvc.EmailRetryPolicy, jobsvc.RetryPolicyForJob(models.NewJob(nil, "email")))

	def := jobsvc.RetryPolicyFor("webhook")
	require.Equal(t, def, jobsvc.RetryPolicyForJob(notification(models.JSONMap{"channelType": "slack"})))
	require.Equal(t, def, jobsvc.RetryPolicyForJob(notification(models.JSONMap{"channelType": "webhook"})))
	require.Equal(t, def, jobsvc.RetryPolicyForJob(notification(nil)), "queued before the field existed")
	require.Equal(t, def, jobsvc.RetryPolicyForJob(notification(models.JSONMap{"channelType": 3})))
	require.Equal(t, def, jobsvc.RetryPolicyForJob(nil))

	other := models.NewJob(nil, "webhook")
	other.Config = models.JSONMap{"channelType": "email"}
	require.Equal(t, def, jobsvc.RetryPolicyForJob(other), "only notification jobs read the channel type")
}

// An email notification job is retried past the default budget, and the clone
// keeps its config.
func TestRetryJob_EmailNotificationBudget(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dbSvc, svc := newSQLiteJobSvc(t)

	job := models.NewJob(nil, "notification")
	job.Status = models.JobStatusRunning
	job.RetryCount = jobsvc.MaxRetryCount
	job.Config = models.JSONMap{"channelType": "email"}
	_, err := dbSvc.DB().NewInsert().Model(job).Exec(ctx)
	require.NoError(t, err)

	clone, err := svc.RetryJob(ctx, job, 0)
	require.NoError(t, err)
	require.Equal(t, jobsvc.MaxRetryCount+1, clone.RetryCount)
	require.Equal(t, "email", clone.Config["channelType"])

	job.RetryCount = jobsvc.EmailRetryPolicy.MaxRetries
	_, err = svc.RetryJob(ctx, job, 0)
	require.ErrorIs(t, err, jobsvc.ErrMaxRetriesReached)
}
