package checks_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
)

type countingInvalidator struct {
	calls int
}

func (c *countingInvalidator) InvalidateAll() { c.calls++ }

// TestGroupMembershipUpdateInvalidatesMaintenanceCache pins issue #1627: moving
// a check into or out of a group changes which maintenance windows cover it, so
// the shared maintenance cache must be dropped on that write — and only then.
func TestGroupMembershipUpdateInvalidatesMaintenanceCache(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	w := newPlacementWorld(t, 0)
	inv := &countingInvalidator{}
	w.svc.SetMaintenanceCacheInvalidator(inv)

	check := w.create(t, checks.CreateCheckRequest{})
	r.Zero(inv.calls, "creating a check has no cached entry to drop")

	group := models.NewCheckGroup(w.org.UID, "API", "api")
	r.NoError(w.db.CreateCheckGroup(ctx, group))

	// A non-membership edit leaves the cache alone.
	name := "renamed"
	_, err := w.svc.UpdateCheck(ctx, w.org.Slug, check.UID, &checks.UpdateCheckRequest{Name: &name})
	r.NoError(err)
	r.Zero(inv.calls, "an edit that does not touch checkGroupUid must not invalidate")

	// Moving into a group drops the cache.
	groupUID := group.UID
	_, err = w.svc.UpdateCheck(ctx, w.org.Slug, check.UID, &checks.UpdateCheckRequest{CheckGroupUID: &groupUID})
	r.NoError(err)
	r.Equal(1, inv.calls, "moving a check into a group must invalidate")

	// Removing from the group is an update with checkGroupUid "" — also a
	// membership change, and must invalidate too.
	empty := ""
	_, err = w.svc.UpdateCheck(ctx, w.org.Slug, check.UID, &checks.UpdateCheckRequest{CheckGroupUID: &empty})
	r.NoError(err)
	r.Equal(2, inv.calls, "removing a check from its group must invalidate")

	// The bulk move path funnels through the same write and invalidates as well.
	resp, err := w.svc.BulkUpdateChecks(ctx, w.org.Slug, bulkRequest(
		[]string{check.UID}, `{"checkGroupUid": "`+group.UID+`"}`, false))
	r.NoError(err)
	r.Empty(resp.Skipped)
	r.Equal(3, inv.calls, "a bulk group move must invalidate")

	// A rejected update writes nothing and must not invalidate.
	unknown := "no-such-group"
	_, err = w.svc.UpdateCheck(ctx, w.org.Slug, check.UID, &checks.UpdateCheckRequest{CheckGroupUID: &unknown})
	r.Error(err)
	r.Equal(3, inv.calls, "a failed update must not invalidate")
}
