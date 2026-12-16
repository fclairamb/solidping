package app

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
)

// TestMonitoringCoverageRoutes covers the access rules, the parameters and the
// section filter of GET /orgs/:org/monitoring-coverage (spec 2026-12-16-30).
//
//nolint:funlen // one scenario per rule of the endpoint
func TestMonitoringCoverageRoutes(t *testing.T) {
	t.Parallel()

	env := newMembersRouteEnv(t)
	r := require.New(t)
	path := "/api/v1/orgs/" + env.orgSlug + "/monitoring-coverage"

	check := models.NewCheck(env.orgUID, "coverage-http", "http")
	r.NoError(env.server.dbService.CreateCheck(t.Context(), check))

	for _, role := range []models.MemberRole{models.MemberRoleUser, models.MemberRoleViewer} {
		resp := env.do(http.MethodGet, path, env.jwts[role], "", nil)
		r.Equal(http.StatusForbidden, resp.StatusCode, role)
		r.Equal(base.ErrorCodeForbidden, decodeErrorCode(t, resp), role)
		_ = resp.Body.Close()
	}

	resp := env.do(http.MethodGet, path, "", "", nil)
	r.Equal(http.StatusUnauthorized, resp.StatusCode)
	_ = resp.Body.Close()

	for name, query := range map[string]string{
		"inverted":         "?from=2026-02-01&to=2026-01-01",
		"more than a year": "?from=2024-01-01&to=2026-01-01",
		"bad date":         "?from=yesterday",
		"bad timezone":     "?timezone=Mars/Base",
		"bad section":      "?section=secrets",
	} {
		resp = env.do(http.MethodGet, path+query, env.jwts[models.MemberRoleAdmin], "", nil)
		r.Equal(http.StatusBadRequest, resp.StatusCode, name)
		r.Equal(base.ErrorCodeValidationError, decodeErrorCode(t, resp), name)
		_ = resp.Body.Close()
	}

	// Default period: the last 90 days.
	var report struct {
		Period struct {
			From time.Time `json:"from"`
			To   time.Time `json:"to"`
		} `json:"period"`
		Summary struct {
			Checks         int `json:"checks"`
			ChecksUnrouted int `json:"checksUnrouted"`
			Members        int `json:"members"`
		} `json:"summary"`
		Checks []struct {
			CheckUID string `json:"checkUid"`
			Routing  string `json:"routing"`
			Reason   string `json:"reason"`
		} `json:"checks"`
		Policies       []json.RawMessage `json:"policies"`
		Members        []json.RawMessage `json:"members"`
		DisabledChecks []json.RawMessage `json:"disabledChecks"`
	}

	resp = env.do(http.MethodGet, path, env.jwts[models.MemberRoleAdmin], "", nil)
	r.Equal(http.StatusOK, resp.StatusCode)
	r.NoError(json.NewDecoder(resp.Body).Decode(&report))
	_ = resp.Body.Close()

	r.InDelta(90*24*time.Hour, report.Period.To.Sub(report.Period.From), float64(time.Second))
	r.Equal(1, report.Summary.Checks)
	r.Equal(1, report.Summary.ChecksUnrouted)
	r.Len(report.Checks, 1)
	r.Equal(check.UID, report.Checks[0].CheckUID)
	r.Equal("none", report.Checks[0].Routing)
	r.Equal("no_policy", report.Checks[0].Reason)
	r.NotNil(report.Policies)
	r.Len(report.Members, report.Summary.Members)
	r.NotNil(report.DisabledChecks)

	// An explicit period, and one section only.
	var section map[string]json.RawMessage

	resp = env.do(http.MethodGet, path+"?from=2026-01-01&to=2026-02-01&section=members",
		env.jwts[models.MemberRoleOwner], "", nil)
	r.Equal(http.StatusOK, resp.StatusCode)
	r.NoError(json.NewDecoder(resp.Body).Decode(&section))
	_ = resp.Body.Close()

	r.Contains(section, "members")
	r.Contains(section, "summary")
	r.NotContains(section, "checks")
	r.NotContains(section, "policies")
	r.JSONEq(`{"from":"2026-01-01T00:00:00Z","to":"2026-02-01T00:00:00Z"}`, string(section["period"]))

	for _, name := range []string{"checks", "policies", "disabledChecks"} {
		section = nil
		resp = env.do(http.MethodGet, path+"?section="+name+"&to=2026-02-01T00:00:00Z",
			env.jwts[models.MemberRoleAdmin], "", nil)
		r.Equal(http.StatusOK, resp.StatusCode, name)
		r.NoError(json.NewDecoder(resp.Body).Decode(&section))
		_ = resp.Body.Close()
		r.Contains(section, name)
		r.NotContains(section, "members", name)
	}

	// Reading the report records no audit event.
	events, err := env.server.dbService.ListEvents(t.Context(), &models.ListEventsFilter{
		OrganizationUID: env.orgUID, Limit: 100,
	})
	r.NoError(err)

	for _, event := range events {
		r.NotContains(string(event.EventType), "coverage")
	}

	resp = env.do(http.MethodGet, "/api/v1/orgs/nope-"+env.orgSlug+"/monitoring-coverage",
		env.jwts[models.MemberRoleOwner], "", nil)
	r.Contains([]int{http.StatusForbidden, http.StatusNotFound}, resp.StatusCode)
	_ = resp.Body.Close()
}
