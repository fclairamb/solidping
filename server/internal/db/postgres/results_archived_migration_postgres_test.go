package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestResultsArchivedColumnPG: migration 044 adds a nullable results.archived,
// and a row written without it reads back null (spec 2026-11-28-02).
func TestResultsArchivedColumnPG(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	s := newCompactionServicePG(t)

	org := models.NewOrganization("archived-col-org", "Archived Col Org")
	r.NoError(s.CreateOrganization(ctx, org))
	check := models.NewCheck(org.UID, "archived-col-check", "http")
	r.NoError(s.CreateCheck(ctx, check))

	var nullable string

	r.NoError(s.db.NewRaw(
		"select is_nullable from information_schema.columns "+
			"where table_name = 'results' and column_name = 'archived'",
	).Scan(ctx, &nullable), "the archived column must exist")
	r.Equal("YES", nullable)

	res := models.NewResult(org.UID, check.UID, models.ResultStatusUp, 10)
	r.NoError(s.CreateResult(ctx, res))

	got, err := s.GetResult(ctx, res.UID)
	r.NoError(err)
	r.Nil(got.Archived)
}

// TestUpsertAggregatedResultKeepsArchivedFlagPG: re-compacting a bucket that was archived never regresses its
// archived flag, and a failing lookup aborts the upsert (spec 2026-11-28-02).
func TestUpsertAggregatedResultKeepsArchivedFlagPG(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	s := newCompactionServicePG(t)
	org := models.NewOrganization("keep-archived-org", "Keep Archived Org")
	r.NoError(s.CreateOrganization(ctx, org))
	check := models.NewCheck(org.UID, "keep-archived-check", "http")
	r.NoError(s.CreateCheck(ctx, check))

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
