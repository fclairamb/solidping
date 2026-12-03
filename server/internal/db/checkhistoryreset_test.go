package db_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
)

type historyResetEnv struct {
	svc   *sqlite.Service
	org   *models.Organization
	check *models.Check
}

func newHistoryResetEnv(t *testing.T) *historyResetEnv {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)

	svc, err := sqlite.New(ctx, sqlite.Config{DataDir: t.TempDir()})
	r.NoError(err)
	t.Cleanup(func() { _ = svc.Close() })
	r.NoError(svc.Initialize(ctx))

	org := models.NewOrganization("reset-org", "Reset")
	r.NoError(svc.CreateOrganization(ctx, org))

	check := models.NewCheck(org.UID, "reset-check", "http")
	r.NoError(svc.CreateCheck(ctx, check))

	return &historyResetEnv{svc: svc, org: org, check: check}
}

func (e *historyResetEnv) addRollup(t *testing.T, periodType string, start time.Time, end *time.Time, region string) {
	t.Helper()

	status := int(models.ResultStatusUp)
	require.NoError(t, e.svc.CreateResult(t.Context(), &models.Result{
		UID: uuid.Must(uuid.NewV7()).String(), OrganizationUID: e.org.UID, CheckUID: e.check.UID,
		Region: &region, PeriodType: periodType, PeriodStart: start, PeriodEnd: end, Status: &status, CreatedAt: start,
	}))
}

func TestBucketEnd(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 1, 31, 10, 0, 0, 0, time.UTC)
	periodEnd := start.Add(15*time.Minute - time.Millisecond)

	tests := []struct {
		name string
		row  models.Result
		want time.Time
	}{
		{"hour", models.Result{PeriodType: models.PeriodTypeHour, PeriodStart: start}, start.Add(time.Hour)},
		{"day", models.Result{PeriodType: models.PeriodTypeDay, PeriodStart: start}, start.AddDate(0, 0, 1)},
		{"month", models.Result{PeriodType: models.PeriodTypeMonth, PeriodStart: start}, start.AddDate(0, 1, 0)},
		{
			"other with period end",
			models.Result{PeriodType: models.PeriodTypeRaw, PeriodStart: start, PeriodEnd: &periodEnd},
			start.Add(15 * time.Minute),
		},
		{"other without period end", models.Result{PeriodType: models.PeriodTypeRaw, PeriodStart: start}, start},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.True(t, tt.want.Equal(db.BucketEnd(&tt.row)), "got %s", db.BucketEnd(&tt.row))
		})
	}
}

// A reset date inside a month bucket moves to the month end, which falls
// inside nothing else: months, days and hours before it all go, deduplicated
// by tier and start in the buckets list (one row per region).
func TestResetCheckHistory_MonthBucketAndDuplicates(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newHistoryResetEnv(t)
	ctx := t.Context()

	month := time.Now().UTC().AddDate(0, -3, 0)
	month = time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.UTC)
	nextMonth := month.AddDate(0, 1, 0)
	monthEnd := nextMonth.Add(-time.Millisecond)

	// Two regions share the same month bucket.
	env.addRollup(t, models.PeriodTypeMonth, month, &monthEnd, "eu")
	env.addRollup(t, models.PeriodTypeMonth, month, &monthEnd, "us")
	env.addRollup(t, models.PeriodTypeMonth, nextMonth, nil, "eu")

	dry, err := env.svc.ResetCheckHistory(ctx, env.org.UID, env.check.UID, month.AddDate(0, 0, 10), true)
	r.NoError(err)
	r.True(nextMonth.Equal(dry.EffectiveBefore))
	r.Equal(int64(2), dry.DeletedResults)
	r.Len(dry.Buckets, 1)
	r.Empty(dry.StatusPageUIDs)

	done, err := env.svc.ResetCheckHistory(ctx, env.org.UID, env.check.UID, month.AddDate(0, 0, 10), false)
	r.NoError(err)
	r.Equal(int64(2), done.DeletedResults)
	r.Zero(done.DeletedIncidents)
}

// A resolved incident without any publication takes the no-publication path.
func TestResetCheckHistory_IncidentWithoutPublication(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newHistoryResetEnv(t)
	ctx := t.Context()

	started := time.Now().UTC().AddDate(0, 0, -10)
	resolved := started.Add(time.Hour)
	incident := models.NewIncident(env.org.UID, env.check.UID, started, "gone")
	incident.State = models.IncidentStateResolved
	incident.ResolvedAt = &resolved
	r.NoError(env.svc.CreateIncident(ctx, incident))

	out, err := env.svc.ResetCheckHistory(ctx, env.org.UID, env.check.UID, time.Now(), false)
	r.NoError(err)
	r.Equal(1, out.DeletedIncidents)
	r.Zero(out.DeletedPublications)

	_, err = env.svc.GetIncident(ctx, env.org.UID, incident.UID)
	r.Error(err)
}

// More incidents than one chunk: every chunk is withdrawn.
func TestResetCheckHistory_ManyIncidents(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("creates 501 incidents")
	}

	r := require.New(t)
	env := newHistoryResetEnv(t)
	ctx := t.Context()

	started := time.Now().UTC().AddDate(0, 0, -10)
	resolved := started.Add(time.Hour)

	for range 501 {
		incident := models.NewIncident(env.org.UID, env.check.UID, started, "bulk")
		incident.State = models.IncidentStateResolved
		incident.ResolvedAt = &resolved
		r.NoError(env.svc.CreateIncident(ctx, incident))
	}

	out, err := env.svc.ResetCheckHistory(ctx, env.org.UID, env.check.UID, time.Now(), false)
	r.NoError(err)
	r.Equal(501, out.DeletedIncidents)
}

// A closed database makes every step fail: the error is returned, not hidden.
func TestResetCheckHistory_DatabaseError(t *testing.T) {
	t.Parallel()

	env := newHistoryResetEnv(t)
	require.NoError(t, env.svc.Close())

	out, err := env.svc.ResetCheckHistory(t.Context(), env.org.UID, env.check.UID, time.Now(), false)
	require.Error(t, err)
	require.Nil(t, out)
}

// A resolved incident published on a status page, with a status update
// threaded under the incident: the publication, the update, the incident and
// its events all go, and the page is reported.
func TestResetCheckHistory_PublicationsAndStatusUpdates(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newHistoryResetEnv(t)
	ctx := t.Context()

	incident, pub, update := seedPublishedIncident(t, env)

	out, err := env.svc.ResetCheckHistory(ctx, env.org.UID, env.check.UID, time.Now(), false)
	r.NoError(err)
	r.Equal(1, out.DeletedIncidents)
	r.Equal(1, out.DeletedPublications)
	r.Len(out.StatusPageUIDs, 1)

	_, err = env.svc.GetIncident(ctx, env.org.UID, incident.UID)
	r.Error(err)

	_, err = env.svc.GetIncidentPublication(ctx, env.org.UID, pub.UID)
	r.Error(err)

	var live int

	r.NoError(env.svc.DB().NewSelect().Model((*models.StatusUpdate)(nil)).
		ColumnExpr("count(*)").Where("uid = ?", update.UID).Where("deleted_at IS NULL").Scan(ctx, &live))
	r.Zero(live)
}

func seedPublishedIncident(
	t *testing.T, env *historyResetEnv,
) (*models.Incident, *models.IncidentPublication, *models.StatusUpdate) {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)

	started := time.Now().UTC().AddDate(0, 0, -10)
	resolved := started.Add(time.Hour)
	incident := models.NewIncident(env.org.UID, env.check.UID, started, "published")
	incident.State = models.IncidentStateResolved
	incident.ResolvedAt = &resolved
	r.NoError(env.svc.CreateIncident(ctx, incident))

	page := models.NewStatusPage(env.org.UID, "Reset page", "reset-page")
	r.NoError(env.svc.CreateStatusPage(ctx, page))

	pub := models.NewIncidentPublication(env.org.UID, page.UID, "Outage", resolved)
	pub.IncidentUID = &incident.UID
	r.NoError(env.svc.CreateIncidentPublication(ctx, pub))

	update := models.NewStatusUpdate(env.org.UID, page.UID, "")
	update.IncidentUID = &incident.UID
	update.Title = "Investigating"
	update.BodyMarkdown = "We are on it"
	update.Kind = models.StatusUpdateKindInvestigating
	r.NoError(env.svc.CreateStatusUpdate(ctx, update))

	return incident, pub, update
}

// Each statement of the reset fails on its own: a trigger aborts it, and the
// error names the step. Nothing is half-deleted since it all runs in one
// transaction.
func TestResetCheckHistory_StatementErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		trigger string
		wantErr string
	}{
		{"delete results", "BEFORE DELETE ON results", "delete results"},
		{"withdraw status updates", "BEFORE UPDATE ON status_updates", "withdraw status updates"},
		{"withdraw publications", "BEFORE UPDATE ON incident_publications", "withdraw incident publications"},
		{"delete events", "BEFORE DELETE ON events", "delete incident events"},
		{"delete incidents", "BEFORE UPDATE ON incidents", "delete incidents"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			env := newHistoryResetEnv(t)
			ctx := t.Context()

			incident, _, _ := seedPublishedIncident(t, env)
			env.addRollup(t, models.PeriodTypeRaw, time.Now().UTC().AddDate(0, 0, -11), nil, "eu")

			_, err := env.svc.DB().ExecContext(ctx,
				"CREATE TRIGGER fail_reset "+tt.trigger+" BEGIN SELECT RAISE(ABORT, 'forced failure'); END")
			r.NoError(err)

			// The events trigger needs a row to fire on.
			event := models.NewEvent(env.org.UID, models.EventTypeIncidentCreated, models.ActorTypeSystem)
			event.IncidentUID = &incident.UID
			r.NoError(env.svc.CreateEvent(ctx, event))

			out, err := env.svc.ResetCheckHistory(ctx, env.org.UID, env.check.UID, time.Now(), false)
			r.ErrorContains(err, tt.wantErr)
			r.Nil(out)

			_, getErr := env.svc.GetIncident(ctx, env.org.UID, incident.UID)
			r.NoError(getErr, "the transaction was rolled back")
		})
	}
}
