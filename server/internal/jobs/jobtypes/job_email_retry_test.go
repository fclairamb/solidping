package jobtypes

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

// TestEmailRetryPolicyKeyMatchesJobType guards the mirror of the email job type
// name inside jobsvc (which cannot import jobdef).
func TestEmailRetryPolicyKeyMatchesJobType(t *testing.T) {
	t.Parallel()

	require.Equal(t, jobsvc.EmailRetryPolicy, jobsvc.RetryPolicyFor(string(jobdef.JobTypeEmail)))
}

// TestEmailJobRun_SendDeferred: a send refused by the local rate limit becomes
// a deferral, not a retryable or permanent failure.
func TestEmailJobRun_SendDeferred(t *testing.T) {
	t.Parallel()

	sender := &mockSender{
		sendFunc: func(context.Context, *email.Message) (*email.SendResult, error) {
			return nil, email.ErrSendDeferred
		},
	}

	run := &EmailJobRun{config: EmailJobConfig{To: []string{"a@acme.test"}, Subject: "s", Text: "t"}}
	jctx := &jobdef.JobContext{
		Job:      &models.Job{UID: "uid", Output: models.JSONMap{}},
		Services: &services.Registry{EmailSender: sender},
		Logger:   slog.Default(),
	}

	err := run.Run(t.Context(), jctx)
	require.Error(t, err)

	after, deferred := jobdef.DeferDelay(err)
	require.True(t, deferred)
	require.GreaterOrEqual(t, after, jobdef.MinDeferDelay)
	require.LessOrEqual(t, after, jobdef.MaxDeferDelay)
	require.False(t, jobdef.IsRetryable(err))
	require.False(t, jobdef.IsPermanent(err))
}

// TestEmailJob_SurvivesTenMinutesOfDialEOF: the relay drops every connection
// (dial failed: EOF) for 10 minutes, then accepts. The email job walks its
// retry clones, each run at its scheduled_at on a simulated clock, and ends in
// success instead of failed.
func TestEmailJob_SurvivesTenMinutesOfDialEOF(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	svc := jobsvc.NewService(dbSvc.DB(), dbSvc, notifier.NewLocalEventNotifier(), nil)

	// elapsed is the simulated time since the first attempt.
	var elapsed time.Duration

	sender := &mockSender{
		sendFunc: func(context.Context, *email.Message) (*email.SendResult, error) {
			if elapsed < 10*time.Minute {
				return nil, fmt.Errorf("failed to dial to SMTP server: %w", io.EOF)
			}

			return &email.SendResult{Sent: true, Message: "ok"}, nil
		},
	}

	job := models.NewJob(nil, string(jobdef.JobTypeEmail))
	job.Status = models.JobStatusRunning
	_, err = dbSvc.DB().NewInsert().Model(job).Exec(ctx)
	require.NoError(t, err)

	run := &EmailJobRun{config: EmailJobConfig{To: []string{"a@acme.test"}, Subject: "s", Text: "t"}}

	for attempt := 1; ; attempt++ {
		require.LessOrEqual(t, attempt, jobsvc.EmailRetryPolicy.MaxRetries+1, "too many attempts")

		jctx := &jobdef.JobContext{
			Job:      job,
			Services: &services.Registry{EmailSender: sender},
			Logger:   slog.Default(),
		}

		runErr := run.Run(ctx, jctx)
		if runErr == nil {
			require.NoError(t, svc.CompleteRunningJob(ctx, job, models.JobStatusSuccess, nil))

			break
		}

		require.True(t, jobdef.IsRetryable(runErr), "dial EOF must be retryable")

		now := time.Now()
		clone, retryErr := svc.RetryJob(ctx, job, jobdef.RetryAfterHint(runErr))
		require.NoError(t, retryErr, "the email gave up after %s", elapsed)

		// Jump the simulated clock to the clone's scheduled_at and claim it.
		elapsed += clone.ScheduledAt.Sub(now)
		job = clone
		_, err = dbSvc.DB().NewUpdate().Model(job).
			Set("status = ?", models.JobStatusRunning).Where("uid = ?", job.UID).Exec(ctx)
		require.NoError(t, err)
		job.Status = models.JobStatusRunning
	}

	var final models.Job
	require.NoError(t, dbSvc.DB().NewSelect().Model(&final).Where("uid = ?", job.UID).Scan(ctx))
	require.Equal(t, models.JobStatusSuccess, final.Status)
	require.GreaterOrEqual(t, elapsed, 10*time.Minute)
}

// TestNotificationConfigKeysMatchRetryPolicy guards the key jobsvc reads to
// give email notifications the long retry budget.
func TestNotificationConfigKeysMatchRetryPolicy(t *testing.T) {
	t.Parallel()

	raw, err := json.Marshal(NotificationJobConfig{ChannelType: string(models.ConnectionTypeEmail)})
	require.NoError(t, err)

	var config models.JSONMap
	require.NoError(t, json.Unmarshal(raw, &config))

	job := models.NewJob(nil, string(jobdef.JobTypeNotification))
	job.Config = config
	require.Equal(t, jobsvc.EmailRetryPolicy, jobsvc.RetryPolicyForJob(job))
}
