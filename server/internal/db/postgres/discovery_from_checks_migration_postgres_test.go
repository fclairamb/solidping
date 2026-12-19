package postgres

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// TestDiscoveryFromChecksMigration_Postgres replays the discovery-from-checks
// section (spec 2026-12-19-02) over rows of the former schema: an existing row
// keeps its promoted check, a duplicate is folded into it, a row whose
// promoted check was deleted goes, and down then up again works.
func TestDiscoveryFromChecksMigration_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()
	r := require.New(t)

	svc, err := New(ctx, &Config{Embedded: true, Port: testsupport.FreePort(t), RunMode: runModeTest})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = svc.Close() })

	if initErr := svc.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	exec := func(block string) {
		for _, stmt := range pgBunSplitRE.Split(block, -1) {
			if !hasSQL(stmt) {
				continue
			}

			_, execErr := svc.DB().ExecContext(ctx, stmt)
			r.NoError(execErr, "statement failed:\n%s", stmt)
		}
	}

	org := models.NewOrganization("acme-migration", "acme")
	r.NoError(svc.CreateOrganization(ctx, org))

	job := models.NewJob(&org.UID, "network_discovery")
	r.NoError(svc.CreateJob(ctx, job))

	live := models.NewCheck(org.UID, "live", "tcp")
	r.NoError(svc.CreateCheck(ctx, live))

	gone := models.NewCheck(org.UID, "gone", "tcp")
	r.NoError(svc.CreateCheck(ctx, gone))
	r.NoError(svc.DeleteCheck(ctx, gone.UID))

	exec(downMigrationSection(t, "discovery-from-checks"))

	insert := func(uid, slug string, promotedTo *string, updated time.Time) {
		_, insertErr := svc.DB().ExecContext(ctx, `insert into discovered_checks
			(uid, organization_uid, job_uid, source, group_key, group_label, name, slug, type, config,
			 promoted_to_check_uid, discovered_at, created_at, updated_at, region)
			values (?, ?, ?, 'lan', '10.0.0.5', '10.0.0.5', ?, ?, 'tcp', '{}', ?, ?, ?, ?, '')`,
			uid, org.UID, job.UID, slug, slug, promotedTo, updated, updated, updated)
		r.NoError(insertErr)
	}

	old := time.Now().Add(-time.Hour)
	insert("11111111-0000-0000-0000-000000000001", "tcp-22", &live.UID, old)
	insert("11111111-0000-0000-0000-000000000002", "tcp-22", nil, time.Now())
	insert("11111111-0000-0000-0000-000000000003", "tcp-80", &gone.UID, old)

	up := migrationSection(t, "discovery-from-checks")
	exec(up)

	type row struct {
		UID       string     `bun:"uid"`
		ItemKey   string     `bun:"item_key"`
		Promoted  *string    `bun:"promoted_to_check_uid"`
		DeletedAt *time.Time `bun:"deleted_at"`
	}

	rows := func() map[string]row {
		var out []row
		r.NoError(svc.DB().NewSelect().TableExpr("discovered_checks").
			Column("uid", "item_key", "promoted_to_check_uid", "deleted_at").Scan(ctx, &out))

		byUID := map[string]row{}
		for _, item := range out {
			byUID[item.UID] = item
		}

		return byUID
	}

	got := rows()
	r.Len(got, 3)

	kept := got["11111111-0000-0000-0000-000000000001"]
	r.Nil(kept.DeletedAt, "the promoted row stays")
	r.Equal(live.UID, *kept.Promoted)
	r.Equal("tcp-22", kept.ItemKey)
	r.NotNil(got["11111111-0000-0000-0000-000000000002"].DeletedAt, "the duplicate is folded")
	r.NotNil(got["11111111-0000-0000-0000-000000000003"].DeletedAt, "a row of a deleted check goes")

	exec(downMigrationSection(t, "discovery-from-checks"))
	exec(up)
	r.Len(rows(), 3)
	r.Nil(rows()["11111111-0000-0000-0000-000000000001"].DeletedAt)
}
