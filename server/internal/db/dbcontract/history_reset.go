package dbcontract

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// runHistoryReset checks ResetCheckHistory (issue #1211) on both engines: the
// effective date moves to the end of the straddled day bucket, the rows and
// the resolved incidents before it go with their publications and status
// updates, a dry run changes nothing.
func runHistoryReset(t *testing.T, fix *fixture) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	check, day, incident, open, pub, page := seedHistoryReset(t, fix)

	before := day.Add(6 * time.Hour)
	effective := day.AddDate(0, 0, 1)

	dry, err := svc.ResetCheckHistory(ctx, fix.org.UID, check.UID, before, true)
	must.NoError(err)
	must.True(effective.Equal(dry.EffectiveBefore), "effective %s", dry.EffectiveBefore)
	must.Equal(int64(2), dry.DeletedResults)
	must.Equal(1, dry.DeletedIncidents)

	_, err = svc.GetIncident(ctx, fix.org.UID, incident.UID)
	must.NoError(err, "a dry run deletes nothing")

	done, err := svc.ResetCheckHistory(ctx, fix.org.UID, check.UID, before, false)
	must.NoError(err)
	must.Equal(int64(2), done.DeletedResults)
	must.Equal(1, done.DeletedIncidents)
	must.Equal(1, done.DeletedPublications)
	must.Equal([]string{page.UID}, done.StatusPageUIDs)
	must.Len(done.Buckets, 2)

	list, err := svc.ListResults(ctx, &models.ListResultsFilter{
		OrganizationUID: fix.org.UID, CheckUIDs: []string{check.UID},
		PeriodTypes: []string{models.PeriodTypeDay}, Limit: 10,
	})
	must.NoError(err)
	must.Len(list.Results, 1)
	must.True(effective.Equal(list.Results[0].PeriodStart.UTC()))

	_, err = svc.GetIncident(ctx, fix.org.UID, incident.UID)
	must.Error(err)

	_, err = svc.GetIncident(ctx, fix.org.UID, open.UID)
	must.NoError(err)

	_, err = svc.GetIncidentPublication(ctx, fix.org.UID, pub.UID)
	must.Error(err)
}

// seedHistoryReset builds the check of runHistoryReset: three day rollups
// around `day`, an incident resolved inside it published on a status page, and
// an open incident.
func seedHistoryReset(t *testing.T, fix *fixture) (
	*models.Check, time.Time, *models.Incident, *models.Incident, *models.IncidentPublication, *models.StatusPage,
) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	check := models.NewCheck(fix.org.UID, "history-reset-check", "http")
	must.NoError(svc.CreateCheck(ctx, check))

	day := time.Now().UTC().AddDate(0, 0, -20).Truncate(24 * time.Hour)
	upStatus := int(models.ResultStatusUp)
	total := 10

	addDay := func(start time.Time) {
		end := start.AddDate(0, 0, 1).Add(-time.Millisecond)
		must.NoError(svc.CreateResult(ctx, &models.Result{
			UID: uuid.Must(uuid.NewV7()).String(), OrganizationUID: fix.org.UID, CheckUID: check.UID,
			PeriodType: models.PeriodTypeDay, PeriodStart: start, PeriodEnd: &end, Status: &upStatus,
			TotalChecks: &total, SuccessfulChecks: &total, CreatedAt: start,
		}))
	}

	addDay(day.AddDate(0, 0, -1))
	addDay(day)
	addDay(day.AddDate(0, 0, 1))

	resolved := day.Add(2 * time.Hour)
	incident := models.NewIncident(fix.org.UID, check.UID, day.Add(time.Hour), "reset me")
	incident.State = models.IncidentStateResolved
	incident.ResolvedAt = &resolved
	must.NoError(svc.CreateIncident(ctx, incident))

	open := models.NewIncident(fix.org.UID, check.UID, day.Add(-time.Hour), "keep me")
	must.NoError(svc.CreateIncident(ctx, open))

	page := models.NewStatusPage(fix.org.UID, "History reset", "history-reset")
	must.NoError(svc.CreateStatusPage(ctx, page))

	pub := models.NewIncidentPublication(fix.org.UID, page.UID, "Outage", resolved)
	pub.IncidentUID = &incident.UID
	must.NoError(svc.CreateIncidentPublication(ctx, pub))

	return check, day, incident, open, pub, page
}
