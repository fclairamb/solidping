package listingtask

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// A manual check (spec 2026-12-19-05, A1 to A3) lists only on "Discover
// now", and what it stops seeing is never flagged gone.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestManualSchedule(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	h := newHarness(t, newSQLite(t), "acme-manual", nil, nil)
	worker := cloudWorker("worker-manual")

	// Positive control: the same check, periodic, starts a listing on an up
	// result.
	periodic := h.sleepCheck("periodic", 3)
	AfterResult(ctx, h.job(periodic, ""), worker.UID, int(models.ResultStatusUp))
	r.Equal(1, h.taskCount(periodic))
	h.drive(worker)

	manual := h.sleepCheck("manual", 3)
	h.setConfig(manual, models.JSONMap{"discoverCount": 3, "discovery": map[string]any{"schedule": "manual"}})

	// An up result starts nothing and stamps nothing.
	AfterResult(ctx, h.job(manual, ""), worker.UID, int(models.ResultStatusUp))
	r.Zero(h.taskCount(manual))
	r.Nil(h.state(manual, "").LastStartedAt)

	// "Discover now" lists.
	out, err := h.srv.RunNow(ctx, manual, "")
	r.NoError(err)
	r.Equal([]RunOutcome{{Region: "", Started: true}}, out)
	h.drive(worker)
	r.Len(h.rows(manual, ""), 3)

	_, err = h.db.DB().NewUpdate().Model((*models.DiscoveredCheck)(nil)).
		Set("promoted_to_check_uid = ?", manual.UID).
		Where("source_check_uid = ?", manual.UID).Where("group_key = ?", "thing-0003").Exec(ctx)
	r.NoError(err)

	// Three manual listings without a thing leave it unflagged.
	h.setConfig(manual, models.JSONMap{"discoverCount": 1, "discovery": map[string]any{"schedule": "manual"}})

	for range 3 {
		_, err = h.srv.RunNow(ctx, manual, "")
		r.NoError(err)
		h.drive(worker)
	}

	r.Zero(h.row(manual, "thing-0003").MissedListings)
	r.Nil(h.row(manual, "thing-0003").GoneAt)
	r.Nil(h.row(manual, "thing-0002").DeletedAt, "a manual check keeps its suggestions")
	r.Len(h.rows(manual, ""), 3)
}
