package postgres

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestStatusPageAggregatesMigrationRoundTripPostgres pins migration 051 on
// Postgres (spec 2026-12-06-02): existing check and group resources survive
// it, the constraint accepts exactly one of check, group or selector, and the
// down migration restores the old two-target constraint (then the up applies
// again cleanly).
func TestStatusPageAggregatesMigrationRoundTripPostgres(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	svc := newPubPG(t)

	org := models.NewOrganization("acme", "Acme")
	r.NoError(svc.CreateOrganization(ctx, org))

	check := models.NewCheck(org.UID, "api", "http")
	r.NoError(svc.CreateCheck(ctx, check))

	group := models.NewCheckGroup(org.UID, "Core", "core")
	r.NoError(svc.CreateCheckGroup(ctx, group))

	page := models.NewStatusPage(org.UID, "Status", "status")
	r.NoError(svc.CreateStatusPage(ctx, page))

	section := models.NewStatusPageSection(page.UID, "Main", "main", 0)
	r.NoError(svc.CreateStatusPageSection(ctx, section))

	checkRes := models.NewStatusPageResource(section.UID, check.UID, 1)
	groupRes := models.NewStatusPageGroupResource(section.UID, group.UID, 2)
	aggRes := models.NewStatusPageAggregateResource(section.UID,
		&models.ResourceSelector{CheckUIDs: []string{check.UID}}, 3)

	for _, res := range []*models.StatusPageResource{checkRes, groupRes, aggRes} {
		r.NoError(svc.CreateStatusPageResource(ctx, res))
	}

	r.NoError(svc.UpdateStatusPageResourceMembers(ctx, aggRes.UID, []string{check.UID}, nil))

	_, err := svc.db.ExecContext(ctx,
		`insert into status_page_resources (uid, section_uid, position) values (gen_random_uuid(), ?, 9)`,
		section.UID)
	r.Error(err, "a row with no target is refused")

	down, err := os.ReadFile(filepath.Join("migrations", "051_v0_66_0.tx.down.sql"))
	r.NoError(err)
	_, err = svc.db.ExecContext(ctx, string(down))
	r.NoError(err)

	resources, err := svc.ListStatusPageResources(ctx, section.UID)
	r.Error(err, "the model reads a selector column the down migration dropped")
	r.Nil(resources)

	var kept int
	r.NoError(svc.db.NewRaw(`select count(*) from status_page_resources where section_uid = ?`, section.UID).
		Scan(ctx, &kept))
	r.Equal(2, kept, "the check and group rows survive, the aggregate row is dropped")

	_, err = svc.db.ExecContext(ctx,
		`insert into status_page_resources (uid, section_uid, check_uid, check_group_uid, position)
		 values (gen_random_uuid(), ?, ?, ?, 9)`, section.UID, check.UID, group.UID)
	r.Error(err, "the old constraint refuses two targets")

	up, err := os.ReadFile(filepath.Join("migrations", "051_v0_66_0.tx.up.sql"))
	r.NoError(err)
	_, err = svc.db.ExecContext(ctx, string(up))
	r.NoError(err)

	resources, err = svc.ListStatusPageResources(ctx, section.UID)
	r.NoError(err)
	r.Len(resources, 2)
	r.Equal(check.UID, *resources[0].CheckUID)
	r.Equal(group.UID, *resources[1].CheckGroupUID)
}
