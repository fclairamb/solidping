package postgres

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestDeclaredIncidentsMigrationPostgres pins migration 045 on PostgreSQL
// (spec 2026-11-29-04): check_uid is nullable, source defaults to 'check' and
// is constrained, the post-mortem columns round-trip, and the check pipeline's
// lookup skips declared incidents.
func TestDeclaredIncidentsMigrationPostgres(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	svc := newPubPG(t)

	org := models.NewOrganization("acme", "Acme")
	r.NoError(svc.CreateOrganization(ctx, org))

	check := models.NewCheck(org.UID, "api", "http")
	r.NoError(svc.CreateCheck(ctx, check))

	var nullable string

	r.NoError(svc.db.NewRaw(
		"select is_nullable from information_schema.columns where table_name = 'incidents' and column_name = 'check_uid'",
	).Scan(ctx, &nullable))
	r.Equal("YES", nullable)

	checkInc := models.NewIncident(org.UID, check.UID, time.Now(), "api is down")
	r.NoError(svc.CreateIncident(ctx, checkInc))

	got, err := svc.GetIncident(ctx, org.UID, checkInc.UID)
	r.NoError(err)
	r.Equal(models.IncidentSourceCheck, got.Source)

	declared := models.NewIncident(org.UID, "", time.Now(), "payments are slow")
	declared.Source = models.IncidentSourceDeclared
	r.NoError(svc.CreateIncident(ctx, declared))

	got, err = svc.GetIncident(ctx, org.UID, declared.UID)
	r.NoError(err)
	r.Empty(got.CheckUID)
	r.Equal(models.IncidentSourceDeclared, got.Source)

	md := "# Post-mortem"
	now := time.Now()
	r.NoError(svc.UpdateIncident(ctx, declared.UID, &models.IncidentUpdate{Postmortem: &md, PostmortemUpdatedAt: &now}))

	got, err = svc.GetIncident(ctx, org.UID, declared.UID)
	r.NoError(err)
	r.Equal(md, *got.Postmortem)

	_, err = svc.db.ExecContext(ctx, "update incidents set source = 'robot' where uid = ?", declared.UID)
	r.Error(err, "source is constrained to check | declared")

	// An empty check uid is "not found", not a uuid syntax error.
	_, err = svc.GetCheck(ctx, org.UID, "")
	r.Error(err)

	checks, err := svc.GetChecksByUIDs(ctx, org.UID, []string{"", check.UID})
	r.NoError(err)
	r.Len(checks, 1)

	resolved := models.IncidentStateResolved
	r.NoError(svc.UpdateIncident(ctx, checkInc.UID, &models.IncidentUpdate{State: &resolved}))

	onCheck := models.NewIncident(org.UID, check.UID, time.Now(), "declared on a check")
	onCheck.Source = models.IncidentSourceDeclared
	r.NoError(svc.CreateIncident(ctx, onCheck))

	_, err = svc.FindActiveIncidentByCheckUID(ctx, check.UID)
	r.Error(err, "a declared incident is not the check's active incident")
}
