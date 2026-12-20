package jobtypes

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/scheduling/review"
)

// TestSchedulingReviewStoresTheLastVerdicts checks that a scheduled review
// stores its verdicts for the dashboard banner, and a forced dry run does not.
func TestSchedulingReviewStoresTheLastVerdicts(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	jctx := &jobdef.JobContext{
		DB:        dbSvc.DB(),
		DBService: dbSvc,
		Logger:    slog.New(slog.DiscardHandler),
	}

	dry := &SchedulingReviewJobRun{config: SchedulingReviewJobConfig{DryRun: true}}
	r.NoError(dry.Run(ctx, jctx))

	last, err := review.LoadLast(ctx, dbSvc)
	r.NoError(err)
	r.Nil(last, "a forced dry run does not replace the stored verdicts")

	scheduled := &SchedulingReviewJobRun{}
	r.NoError(scheduled.Run(ctx, jctx))

	last, err = review.LoadLast(ctx, dbSvc)
	r.NoError(err)
	r.NotNil(last)
}
