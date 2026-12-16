package jobtypes

// Audit retention per organization (spec 2026-12-16-32): the sweep keeps an
// organization's events as long as the organization asked, never less.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/utils/clock"
)

// newOrgRetentionWorld is the events cleanup context with a fake clock, a
// server window of 365 days and a maximum of 1095, and a second organization.
func newOrgRetentionWorld(t *testing.T) (*orgRetentionWorld, time.Time) {
	t.Helper()

	jctx, dbSvc, first := newEventsCleanupTestContext(t, 365)
	jctx.AppConfig.Audit.RetentionMaxDays = 1095

	now := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	jctx.Services.Clock = clock.NewFake(now)

	second := models.NewOrganization("acme-two", "Acme Two")
	require.NoError(t, dbSvc.CreateOrganization(t.Context(), second))

	return &orgRetentionWorld{jctx: jctx, db: dbSvc, first: first, second: second.UID}, now
}

func TestEventsCleanupHonorsTheOrganizationRetention(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	w, now := newOrgRetentionWorld(t)
	r.NoError(w.db.SetOrgParameter(t.Context(), w.second, audit.ParamKeyRetentionDays, 730, false))

	firstMid := seedEventAt(t, w.db, w.first, now.AddDate(0, 0, -400))
	firstOld := seedEventAt(t, w.db, w.first, now.AddDate(0, 0, -800))
	secondMid := seedEventAt(t, w.db, w.second, now.AddDate(0, 0, -400))
	secondOld := seedEventAt(t, w.db, w.second, now.AddDate(0, 0, -800))
	secondRecent := seedEventAt(t, w.db, w.second, now.AddDate(0, 0, -10))

	r.NoError((&EventsCleanupJobRun{}).Run(t.Context(), w.jctx))

	first := eventUIDs(t, w.db, w.first)
	r.False(first[firstMid], "400 days is past the server window: the first organization loses it")
	r.False(first[firstOld])

	second := eventUIDs(t, w.db, w.second)
	r.True(second[secondMid], "the second organization keeps 730 days")
	r.False(second[secondOld], "800 days is past its 730")
	r.True(second[secondRecent])
}

// A value above the maximum is clamped, not honored: the operator lowered the
// maximum after the organization set it.
func TestEventsCleanupClampsToTheMaximum(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	w, now := newOrgRetentionWorld(t)
	w.jctx.AppConfig.Audit.RetentionMaxDays = 500
	r.NoError(w.db.SetOrgParameter(t.Context(), w.second, audit.ParamKeyRetentionDays, 730, false))

	kept := seedEventAt(t, w.db, w.second, now.AddDate(0, 0, -450))
	gone := seedEventAt(t, w.db, w.second, now.AddDate(0, 0, -600))

	r.NoError((&EventsCleanupJobRun{}).Run(t.Context(), w.jctx))

	second := eventUIDs(t, w.db, w.second)
	r.True(second[kept])
	r.False(second[gone])
}

// An organization whose value cannot be parsed loses nothing in the run; the
// other organization (positive control) is still swept.
func TestEventsCleanupSkipsAnUnreadableOrganization(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	w, now := newOrgRetentionWorld(t)
	r.NoError(w.db.SetOrgParameter(t.Context(), w.second, audit.ParamKeyRetentionDays, "forever-ish", false))

	firstOld := seedEventAt(t, w.db, w.first, now.AddDate(0, 0, -800))
	secondOld := seedEventAt(t, w.db, w.second, now.AddDate(0, 0, -800))

	r.NoError((&EventsCleanupJobRun{}).Run(t.Context(), w.jctx))

	r.False(eventUIDs(t, w.db, w.first)[firstOld])
	r.True(eventUIDs(t, w.db, w.second)[secondOld], "an unreadable retention deletes nothing of that organization")
}

// When the organization values cannot be listed, nothing is deleted at all:
// the server sweep could otherwise remove events an organization keeps.
func TestEventsCleanupListFailureDeletesNothing(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	w, now := newOrgRetentionWorld(t)
	firstOld := seedEventAt(t, w.db, w.first, now.AddDate(0, 0, -800))
	fault := failQueries(w.jctx.DB, `"parameters"`, "SELECT")

	err := (&EventsCleanupJobRun{}).Run(t.Context(), w.jctx)
	fault.requireFired(t)
	fault.disarm()

	r.Error(err)
	r.True(eventUIDs(t, w.db, w.first)[firstOld])
}

// A failing organization delete stops the run as retryable.
func TestEventsCleanupOrgDeleteFailureIsRetryable(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	w, now := newOrgRetentionWorld(t)
	r.NoError(w.db.SetOrgParameter(t.Context(), w.second, audit.ParamKeyRetentionDays, 730, false))
	secondOld := seedEventAt(t, w.db, w.second, now.AddDate(0, 0, -800))
	fault := failQueries(w.jctx.DB, `"events"`, "DELETE")

	err := (&EventsCleanupJobRun{}).Run(t.Context(), w.jctx)
	fault.requireFired(t)
	fault.disarm()

	r.Error(err)
	r.True(eventUIDs(t, w.db, w.second)[secondOld])
}

// The batch ceiling is one budget for the run: two batches spent on the
// organization override leave none for the server sweep.
func TestEventsCleanupSharesTheBatchCeiling(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	w, now := newOrgRetentionWorld(t)
	r.NoError(w.db.SetOrgParameter(t.Context(), w.second, audit.ParamKeyRetentionDays, 730, false))

	for i := range 6 {
		seedEventAt(t, w.db, w.second, now.AddDate(0, 0, -800-i))
		seedEventAt(t, w.db, w.first, now.AddDate(0, 0, -800-i))
	}

	r.NoError((&EventsCleanupJobRun{batchSize: 2, maxBatches: 2}).Run(t.Context(), w.jctx))

	r.Len(eventUIDs(t, w.db, w.second), 2, "two batches of two from the organization override")
	r.Len(eventUIDs(t, w.db, w.first), 6, "no batch left for the server sweep")
}

func TestOrgAuditRetentionDays(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	w, _ := newOrgRetentionWorld(t)
	ctx := t.Context()

	r.Equal(365, orgAuditRetentionDays(ctx, w.jctx, w.second))

	r.NoError(w.db.SetOrgParameter(ctx, w.second, audit.ParamKeyRetentionDays, 730, false))
	r.Equal(730, orgAuditRetentionDays(ctx, w.jctx, w.second))
	r.Equal(730, NewAuditStreamEngine(ctx, w.jctx).OrgRetentionDays(ctx, w.second), "the stream engine is wired")

	r.NoError(w.db.SetOrgParameter(ctx, w.second, audit.ParamKeyRetentionDays, "soon", false))
	r.Zero(orgAuditRetentionDays(ctx, w.jctx, w.second), "unreadable: the sweep keeps it, no gap to report")

	r.Equal(365, orgAuditRetentionDays(ctx, nil, w.second), "no job context: the defaults")
}

type orgRetentionWorld struct {
	jctx   *jobdef.JobContext
	db     db.Service
	first  string
	second string
}
