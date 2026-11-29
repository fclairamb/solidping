package sqlite

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestDeclaredIncidentsMigration pins migration 045 on SQLite (spec
// 2026-11-29-04): incidents.check_uid is nullable after the rebuild, source
// defaults to 'check' and accepts only check | declared, the post-mortem
// columns round-trip, and the rebuilt table keeps its foreign keys and
// indexes.
func TestDeclaredIncidentsMigration(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	s, org, check := newCompactionEnv(t)

	var notNull int

	r.NoError(s.db.NewRaw(
		"select \"notnull\" from pragma_table_info('incidents') where name = 'check_uid'",
	).Scan(ctx, &notNull))
	r.Zero(notNull, "check_uid must be nullable")

	for _, col := range []string{"source", "postmortem", "postmortem_updated_at", "postmortem_updated_by"} {
		var count int

		r.NoError(s.db.NewRaw(
			"select count(*) from pragma_table_info('incidents') where name = ?", col,
		).Scan(ctx, &count))
		r.Equal(1, count, "column %s", col)
	}

	for _, idx := range []string{
		"incidents_organization_number_idx", "uq_active_degraded_incident", "idx_incidents_org_source_active",
	} {
		var count int

		r.NoError(s.db.NewRaw(
			"select count(*) from sqlite_master where type = 'index' and name = ?", idx,
		).Scan(ctx, &count))
		r.Equal(1, count, "index %s", idx)
	}

	// A check incident keeps the 'check' source.
	checkInc := models.NewIncident(org.UID, check.UID, time.Now(), "api is down")
	r.NoError(s.CreateIncident(ctx, checkInc))

	got, err := s.GetIncident(ctx, org.UID, checkInc.UID)
	r.NoError(err)
	r.Equal(models.IncidentSourceCheck, got.Source)
	r.Equal(check.UID, got.CheckUID)

	// A declared incident without a check stores NULL and reads back "".
	declared := models.NewIncident(org.UID, "", time.Now(), "payments are slow")
	declared.Source = models.IncidentSourceDeclared
	r.NoError(s.CreateIncident(ctx, declared))

	var nullCount int

	r.NoError(s.db.NewRaw(
		"select count(*) from incidents where uid = ? and check_uid is null", declared.UID,
	).Scan(ctx, &nullCount))
	r.Equal(1, nullCount)

	got, err = s.GetIncident(ctx, org.UID, declared.UID)
	r.NoError(err)
	r.Empty(got.CheckUID)
	r.Equal(models.IncidentSourceDeclared, got.Source)
	r.Positive(got.Number)

	// The post-mortem columns round-trip.
	md := "# Post-mortem"
	now := time.Now().UTC().Truncate(time.Second)
	r.NoError(s.UpdateIncident(ctx, declared.UID, &models.IncidentUpdate{Postmortem: &md, PostmortemUpdatedAt: &now}))

	got, err = s.GetIncident(ctx, org.UID, declared.UID)
	r.NoError(err)
	r.NotNil(got.Postmortem)
	r.Equal(md, *got.Postmortem)
	r.NotNil(got.PostmortemUpdatedAt)

	// The source check constraint refuses anything else.
	_, err = s.db.ExecContext(ctx, "update incidents set source = 'robot' where uid = ?", declared.UID)
	r.Error(err)

	// The check pipeline never sees the declared incident.
	onCheck := models.NewIncident(org.UID, check.UID, time.Now(), "declared on a check")
	onCheck.Source = models.IncidentSourceDeclared
	r.NoError(s.UpdateIncident(ctx, checkInc.UID, &models.IncidentUpdate{State: ptrState(models.IncidentStateResolved)}))
	r.NoError(s.CreateIncident(ctx, onCheck))

	_, err = s.FindActiveIncidentByCheckUID(ctx, check.UID)
	r.Error(err, "a declared incident is not the check's active incident")

	// No child row points at a missing incident after the rebuild.
	rows, err := s.DB().QueryContext(ctx, "pragma foreign_key_check")
	r.NoError(err)

	defer func() { _ = rows.Close() }()

	r.False(rows.Next(), "foreign_key_check must report nothing")
	r.NoError(rows.Err())
}

func ptrState(state models.IncidentState) *models.IncidentState { return &state }
