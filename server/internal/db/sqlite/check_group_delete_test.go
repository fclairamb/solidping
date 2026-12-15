package sqlite

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Issue #1504: deleting a check group must expel its direct member checks
// (clearing check_group_uid) in the same transaction, instead of leaving
// them pointing at a soft-deleted group.

func TestCheckGroupDelete_UngroupsChecks(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	svc, err := New(ctx, Config{InMemory: true})
	r.NoError(err)
	t.Cleanup(func() { _ = svc.Close() })
	r.NoError(svc.Initialize(ctx))

	org := models.NewOrganization("ungroup", "Ungroup")
	r.NoError(svc.CreateOrganization(ctx, org))

	group := models.NewCheckGroup(org.UID, "Payments", "payments")
	r.NoError(svc.CreateCheckGroup(ctx, group))

	check := models.NewCheck(org.UID, "api", "http")
	check.CheckGroupUID = &group.UID
	r.NoError(svc.CreateCheck(ctx, check))

	// Soft-delete the member first: the bulk ungroup has no deleted_at filter,
	// so even an invisible member must lose the dangling pointer.
	r.NoError(svc.DeleteCheck(ctx, check.UID))

	r.NoError(svc.DeleteCheckGroup(ctx, group.UID))

	var groupUID any
	err = svc.DB().NewSelect().
		Table("checks").
		Column("check_group_uid").
		Where("uid = ?", check.UID).
		Scan(ctx, &groupUID)
	r.NoError(err)
	r.Nil(groupUID, "the soft-deleted member check lost its group too")
}

func TestCheckGroupDelete_RollsBackAtomically(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	svc, err := New(ctx, Config{InMemory: true})
	r.NoError(err)
	t.Cleanup(func() { _ = svc.Close() })
	r.NoError(svc.Initialize(ctx))

	org := models.NewOrganization("atomic", "Atomic")
	r.NoError(svc.CreateOrganization(ctx, org))

	group := models.NewCheckGroup(org.UID, "Payments", "payments")
	r.NoError(svc.CreateCheckGroup(ctx, group))

	// A member check is required: with no rows to update the abort trigger
	// never fires.
	check := models.NewCheck(org.UID, "api", "http")
	check.CheckGroupUID = &group.UID
	r.NoError(svc.CreateCheck(ctx, check))

	// Abort the member-clear UPDATE: the whole delete must roll back, leaving
	// the group alive.
	_, err = svc.DB().ExecContext(ctx,
		"CREATE TRIGGER no_checks_update BEFORE UPDATE ON checks BEGIN SELECT RAISE(ABORT, 'refused by test'); END")
	r.NoError(err)

	r.Error(svc.DeleteCheckGroup(ctx, group.UID))

	_, err = svc.GetCheckGroup(ctx, org.UID, group.UID)
	r.NoError(err, "the group is not soft-deleted: the transaction rolled back")
}
