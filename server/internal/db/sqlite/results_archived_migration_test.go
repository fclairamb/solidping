package sqlite

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestResultsArchivedColumn: migration 044 adds a nullable results.archived,
// and a row written without it reads back null (spec 2026-11-28-02).
func TestResultsArchivedColumn(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s, org, check := newCompactionEnv(t)

	var notNull int

	r.NoError(s.db.NewRaw(
		"select \"notnull\" from pragma_table_info('results') where name = 'archived'",
	).Scan(t.Context(), &notNull), "the archived column must exist")
	r.Zero(notNull, "the column must be nullable")

	res := models.NewResult(org.UID, check.UID, models.ResultStatusUp, 10)
	r.NoError(s.CreateResult(t.Context(), res))

	got, err := s.GetResult(t.Context(), res.UID)
	r.NoError(err)
	r.Nil(got.Archived)
}

// TestUpsertAggregatedResultKeepsArchivedFlag: re-compacting a bucket that was archived never regresses its
// archived flag, and a failing lookup aborts the upsert (spec 2026-11-28-02).
func TestUpsertAggregatedResultKeepsArchivedFlag(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	s, org, check := newCompactionEnv(t)

	start := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Hour)
	rollup := func(archived *bool) *models.Result {
		end := start.Add(time.Hour - time.Millisecond)
		total := 3

		return &models.Result{
			UID: uuid.NewString(), OrganizationUID: org.UID, CheckUID: check.UID,
			PeriodType: models.PeriodTypeHour, PeriodStart: start, PeriodEnd: &end,
			TotalChecks: &total, SuccessfulChecks: &total, CreatedAt: start, Archived: archived,
		}
	}

	yes := true
	r.NoError(s.UpsertAggregatedResult(ctx, rollup(&yes)))

	// A later compaction without archiving keeps the flag.
	again := rollup(nil)
	r.NoError(s.UpsertAggregatedResult(ctx, again))
	r.NotNil(again.Archived)
	r.True(*again.Archived)

	got, err := s.GetResult(ctx, again.UID)
	r.NoError(err)
	r.NotNil(got.Archived)
	r.True(*got.Archived)

	// A bucket that was never archived stays unflagged.
	start = start.Add(-time.Hour)
	fresh := rollup(nil)
	r.NoError(s.UpsertAggregatedResult(ctx, fresh))
	r.Nil(fresh.Archived)

	// A failing lookup is returned and nothing is written.
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()

	r.Error(s.db.RunInTx(ctx, nil, func(_ context.Context, tx bun.Tx) error {
		return upsertAggregatedResultTx(canceledCtx, tx, rollup(nil))
	}))
}
