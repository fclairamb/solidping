package checkgroups_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/checkgroups"
)

type countingInvalidator struct {
	calls int
}

func (c *countingInvalidator) InvalidateAll() { c.calls++ }

// TestGroupMoveAndDeleteInvalidateMaintenanceCache pins issue #1627: a parent
// move changes which maintenance windows cover the group's subtree, and a
// delete detaches its member checks, so both must drop the shared cache.
func TestGroupMoveAndDeleteInvalidateMaintenanceCache(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	t.Cleanup(func() { _ = dbSvc.Close() })
	r.NoError(dbSvc.Initialize(ctx))

	org := models.NewOrganization("acme-groups", "Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	svc := checkgroups.NewService(dbSvc)
	inv := &countingInvalidator{}
	svc.SetMaintenanceCacheInvalidator(inv)

	root, err := svc.CreateCheckGroup(ctx, org.Slug, checkgroups.CreateCheckGroupRequest{Name: "Platform"})
	r.NoError(err)
	child, err := svc.CreateCheckGroup(ctx, org.Slug, checkgroups.CreateCheckGroupRequest{Name: "Payments"})
	r.NoError(err)
	r.Zero(inv.calls, "group creation has no cached entry to drop")

	// An update that does not move the parent changes no membership.
	name := "Payments API"
	_, err = svc.UpdateCheckGroup(ctx, org.Slug, child.UID, checkgroups.UpdateCheckGroupRequest{Name: &name})
	r.NoError(err)
	r.Zero(inv.calls, "a non-move update must not invalidate")

	// Moving under a parent changes which ancestor windows cover the subtree.
	_, err = svc.UpdateCheckGroup(ctx, org.Slug, child.UID, checkgroups.UpdateCheckGroupRequest{ParentUID: &root.UID})
	r.NoError(err)
	r.Equal(1, inv.calls, "a parent move must invalidate")

	// Moving back to the top level is a move too.
	top := ""
	_, err = svc.UpdateCheckGroup(ctx, org.Slug, child.UID, checkgroups.UpdateCheckGroupRequest{ParentUID: &top})
	r.NoError(err)
	r.Equal(2, inv.calls, "moving to the top level must invalidate")

	// Deleting a group detaches its checks / re-parents sub-groups.
	r.NoError(svc.DeleteCheckGroup(ctx, org.Slug, child.UID))
	r.Equal(3, inv.calls, "deleting a group must invalidate")

	// A failed delete changes nothing.
	err = svc.DeleteCheckGroup(ctx, org.Slug, "no-such-group")
	r.Error(err)
	r.Equal(3, inv.calls, "a failed delete must not invalidate")
}
