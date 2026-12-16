package db_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
)

// A failing statement rolls the whole pause back (spec 2026-12-16-21): the
// sample is never left disabled with jobs, or marked with its jobs gone.
func TestPauseUnavailableSampleRollsBack(t *testing.T) {
	t.Parallel()

	for name, trigger := range map[string]string{
		"update": `create trigger refuse_pause before update of sample_state on checks
			when new.sample_state = 'unavailable' begin select raise(abort, 'refused'); end`,
		"delete jobs": `create trigger refuse_job_delete before delete on check_jobs
			begin select raise(abort, 'refused'); end`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			ctx := t.Context()

			svc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
			r.NoError(err)
			t.Cleanup(func() { _ = svc.Close() })
			r.NoError(svc.Initialize(ctx))

			org := models.NewOrganization("pause-org", "Pause")
			r.NoError(svc.CreateOrganization(ctx, org))

			pending := models.SampleStatePending
			check := models.NewCheck(org.UID, "sample-http", "http")
			check.SampleState = &pending
			r.NoError(svc.CreateCheck(ctx, check))
			r.NoError(svc.CreateCheckJob(ctx, models.NewCheckJob(org.UID, check.UID, check.Period)))

			before, err := svc.ListCheckJobsByCheckUID(ctx, check.UID)
			r.NoError(err)
			r.NotEmpty(before)

			_, err = svc.DB().ExecContext(ctx, trigger)
			r.NoError(err)

			paused, err := svc.PauseUnavailableSample(ctx, check.UID, time.Now())
			r.Error(err)
			r.False(paused)

			reloaded, err := svc.GetCheck(ctx, org.UID, check.UID)
			r.NoError(err)
			r.True(reloaded.Enabled)
			r.Equal(models.SampleStatePending, *reloaded.SampleState)

			jobs, err := svc.ListCheckJobsByCheckUID(ctx, check.UID)
			r.NoError(err)
			r.Len(jobs, len(before))
		})
	}
}
