package checks_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/systemconfig"
)

func recentFailuresRouter(svc *checks.Service) *httpx.Router {
	handler := checks.NewHandler(svc, &config.Config{})
	router := httpx.New()
	group := router.NewGroup("/api/v1/orgs/:org/checks")
	group.GET("/recent-failures", handler.GetRecentFailures)

	return router
}

func seedRecentCheck(t *testing.T, dbSvc db.Service, orgUID, slug string) *models.Check {
	t.Helper()

	check := models.NewCheck(orgUID, slug, "http")
	check.Status = models.CheckStatusUp
	name := "Check " + slug
	check.Name = &name
	require.NoError(t, dbSvc.CreateCheck(t.Context(), check))

	return check
}

func seedRecentRun(
	t *testing.T, dbSvc db.Service, check *models.Check, status models.ResultStatus, age time.Duration,
) {
	t.Helper()

	result := models.NewResult(check.OrganizationUID, check.UID, status, 12)
	result.PeriodStart = time.Now().UTC().Add(-age)
	result.Output = models.JSONMap{"error": "connection refused"}
	region := "us-east"
	result.Region = &region
	require.NoError(t, dbSvc.CreateResult(t.Context(), result))
}

func seedRecentIncident(
	t *testing.T, dbSvc db.Service, check *models.Check, resolvedAgo *time.Duration,
) *models.Incident {
	t.Helper()

	incident := models.NewIncident(check.OrganizationUID, check.UID, time.Now().UTC().Add(-72*time.Hour), "down")
	if resolvedAgo != nil {
		resolved := time.Now().UTC().Add(-*resolvedAgo)
		incident.State = models.IncidentStateResolved
		incident.ResolvedAt = &resolved
	}

	require.NoError(t, dbSvc.CreateIncident(t.Context(), incident))

	return incident
}

func getRecentFailures(
	t *testing.T, router *httpx.Router, orgSlug, query string,
) checks.RecentFailuresResponse {
	t.Helper()

	code, body := getJSON(t, router, "/api/v1/orgs/"+orgSlug+"/checks/recent-failures"+query)
	require.Equal(t, http.StatusOK, code, string(body))

	var response checks.RecentFailuresResponse
	require.NoError(t, json.Unmarshal(body, &response))

	return response
}

func TestGetRecentFailuresEmptyOrg(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	svc, _, org := newStatsService(t, "recent-empty")

	code, body := getJSON(t, recentFailuresRouter(svc), "/api/v1/orgs/"+org.Slug+"/checks/recent-failures")
	r.Equal(http.StatusOK, code)
	r.Contains(string(body), `"data":[]`)
	r.Contains(string(body), `"total":0`)
	r.Contains(string(body), `"hours":24`)
}

func TestGetRecentFailuresShape(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	svc, dbSvc, org := newStatsService(t, "recent-shape")
	router := recentFailuresRouter(svc)

	blip := seedRecentCheck(t, dbSvc, org.UID, "blip")
	seedRecentRun(t, dbSvc, blip, models.ResultStatusTimeout, time.Minute)

	active := seedRecentCheck(t, dbSvc, org.UID, "active")
	seedRecentRun(t, dbSvc, active, models.ResultStatusDown, 2*time.Minute)
	// An older incident of the same check: the most recent one is reported.
	older := 12 * time.Hour
	seedRecentIncident(t, dbSvc, active, &older)
	activeIncident := seedRecentIncident(t, dbSvc, active, nil)

	resolved := seedRecentCheck(t, dbSvc, org.UID, "resolved")
	seedRecentRun(t, dbSvc, resolved, models.ResultStatusError, 3*time.Minute)
	hour := time.Hour
	resolvedIncident := seedRecentIncident(t, dbSvc, resolved, &hour)

	longGone := seedRecentCheck(t, dbSvc, org.UID, "long-gone")
	seedRecentRun(t, dbSvc, longGone, models.ResultStatusDown, 4*time.Minute)
	days := 48 * time.Hour
	seedRecentIncident(t, dbSvc, longGone, &days)

	// A sample that never worked stays out.
	sample := seedRecentCheck(t, dbSvc, org.UID, "sample")
	pending := models.SampleStatePending
	r.NoError(dbSvc.UpdateCheck(t.Context(), sample.UID, &models.CheckUpdate{SampleState: &pending}))
	seedRecentRun(t, dbSvc, sample, models.ResultStatusDown, time.Minute)

	response := getRecentFailures(t, router, org.Slug, "")
	r.Equal(4, response.Total)
	r.Len(response.Data, 4)

	slugs := make([]string, len(response.Data))
	bySlug := map[string]checks.RecentFailuresCheck{}

	for i, row := range response.Data {
		slugs[i] = row.CheckSlug
		bySlug[row.CheckSlug] = row
	}

	r.Equal([]string{"blip", "resolved", "long-gone", "active"}, slugs)

	row := bySlug["blip"]
	r.Equal(blip.UID, row.CheckUID)
	r.Equal("Check blip", row.CheckName)
	r.Equal("http", row.CheckType)
	r.Equal("up", row.CheckStatus)
	r.True(row.CheckEnabled)
	r.Equal(1, row.FailureCount)
	r.Nil(row.Incident)
	r.Len(row.Failures, 1)
	r.Equal("timeout", row.Failures[0].Status)
	r.Equal("connection refused", row.Failures[0].FailureReason)
	r.Equal("us-east", *row.Failures[0].Region)
	r.InDelta(12, *row.Failures[0].DurationMs, 0.01)
	r.NotEmpty(row.Failures[0].UID)

	r.Equal(&checks.RecentFailuresIncident{
		UID: activeIncident.UID, Number: activeIncident.Number, State: "active",
	}, bySlug["active"].Incident)
	r.Equal(&checks.RecentFailuresIncident{
		UID: resolvedIncident.UID, Number: resolvedIncident.Number, State: "resolved",
	}, bySlug["resolved"].Incident)
	r.Nil(bySlug["long-gone"].Incident)

	limited := getRecentFailures(t, router, org.Slug, "?limit=1&q=resolved")
	r.Equal(1, limited.Total)
	r.Equal("resolved", limited.Data[0].CheckSlug)
}

func TestGetRecentFailuresShortRetention(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	svc, dbSvc, org := newStatsService(t, "recent-retention")

	r.NoError(dbSvc.SetSystemParameter(
		t.Context(), string(systemconfig.KeyPerfAggRetentionRawHours), 6, false))

	check := seedRecentCheck(t, dbSvc, org.UID, "old-run")
	seedRecentRun(t, dbSvc, check, models.ResultStatusDown, 8*time.Hour)

	response := getRecentFailures(t, recentFailuresRouter(svc), org.Slug, "")
	r.Equal(6, response.Window.Hours)
	r.WithinDuration(time.Now().Add(-6*time.Hour), response.Window.PeriodStartAfter, time.Minute)
	r.Zero(response.Total)
}

func TestGetRecentFailuresErrors(t *testing.T) {
	t.Parallel()

	svc, _, org := newStatsService(t, "recent-errors")
	router := recentFailuresRouter(svc)

	for _, query := range []string{"status=bogus", "limit=abc", "limit=0"} {
		code, body := getJSON(t, router, "/api/v1/orgs/"+org.Slug+"/checks/recent-failures?"+query)
		require.Equal(t, http.StatusBadRequest, code, query)
		require.Contains(t, string(body), "VALIDATION_ERROR", query)
	}

	code, body := getJSON(t, router, "/api/v1/orgs/no-such-org/checks/recent-failures")
	require.Equal(t, http.StatusNotFound, code)
	require.Contains(t, string(body), "ORGANIZATION_NOT_FOUND")
}
