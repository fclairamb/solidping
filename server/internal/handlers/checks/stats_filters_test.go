package checks_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkfilter"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

// statsRouter serves GET /checks and GET /checks/stats of svc.
func statsRouter(svc *checks.Service) *httpx.Router {
	handler := checks.NewHandler(svc, &config.Config{})
	router := httpx.New()
	group := router.NewGroup("/api/v1/orgs/:org/checks")
	group.GET("", handler.ListChecks)
	group.GET("/stats", handler.GetCheckStats)

	return router
}

// getJSON runs a GET on router and returns the status and the raw body.
func getJSON(t *testing.T, router *httpx.Router, path string) (int, []byte) {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	return rec.Code, rec.Body.Bytes()
}

// filteredStatsFixture seeds an org with two groups, a label, three types and
// a few statuses, each check with its own raw results, and returns the group
// UIDs.
func filteredStatsFixture(t *testing.T, dbSvc db.Service, org *models.Organization) (string, string) {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)

	prod := models.NewCheckGroup(org.UID, "Production", "production")
	r.NoError(dbSvc.CreateCheckGroup(ctx, prod))
	staging := models.NewCheckGroup(org.UID, "Staging", "staging")
	r.NoError(dbSvc.CreateCheckGroup(ctx, staging))

	label, err := dbSvc.GetOrCreateLabel(ctx, org.UID, "env", "prod")
	r.NoError(err)

	now := time.Now().UTC()

	rows := []struct {
		slug, kind string
		status     models.CheckStatus
		enabled    bool
		group      *models.CheckGroup
		labeled    bool
		up, down   int
	}{
		{"api-prod", "http", models.CheckStatusUp, true, prod, true, 4, 0},
		{"db-prod", "tcp", models.CheckStatusDown, true, prod, true, 1, 3},
		{"web-prod-paused", "http", models.CheckStatusDown, false, prod, false, 2, 0},
		{"api-staging", "http", models.CheckStatusDown, true, staging, true, 0, 2},
		{"dns-loose", "dns", models.CheckStatusWarning, true, nil, false, 5, 1},
	}

	for _, row := range rows {
		check := models.NewCheck(org.UID, row.slug, row.kind)
		check.Config = models.JSONMap{"url": "https://example.com"}
		check.Status = row.status
		check.Enabled = row.enabled

		if row.group != nil {
			check.CheckGroupUID = &row.group.UID
		}

		r.NoError(dbSvc.CreateCheck(ctx, check))

		if row.labeled {
			r.NoError(dbSvc.SetCheckLabels(ctx, check.UID, []string{label.UID}))
		}

		for i := range row.up + row.down {
			status := models.ResultStatusUp
			if i >= row.up {
				status = models.ResultStatusDown
			}

			result := models.NewResult(org.UID, check.UID, status, 10)
			result.PeriodStart = now.Add(-time.Duration(i+1) * time.Minute)
			r.NoError(dbSvc.CreateResult(ctx, result))
		}
	}

	return prod.UID, staging.UID
}

// runFilteredStatsMatchList checks, on one engine, that the filtered stats
// describe exactly the rows GET /checks returns for the same parameters (spec
// 2026-12-18-12): total, enabled + disabled, byStatus, and the availability
// of the listed checks.
func runFilteredStatsMatchList(t *testing.T, svc *checks.Service, dbSvc db.Service, org *models.Organization) {
	t.Helper()

	prodUID, stagingUID := filteredStatsFixture(t, dbSvc, org)
	router := statsRouter(svc)
	base := "/api/v1/orgs/" + org.Slug + "/checks"

	cases := []struct {
		name  string
		query url.Values
		total int
	}{
		{"group", url.Values{"checkGroupUid": {prodUID}}, 3},
		{"other group", url.Values{"checkGroupUid": {stagingUID}}, 1},
		{"ungrouped", url.Values{"checkGroupUid": {"none"}}, 1},
		{"label", url.Values{"labels": {"env:prod"}}, 3},
		{"search", url.Values{"q": {"api"}}, 2},
		{"type", url.Values{"type": {"http"}}, 3},
		{"status", url.Values{"status": {"down"}}, 2},
		{"disabled", url.Values{"status": {"disabled"}}, 1},
		{"group and status", url.Values{"checkGroupUid": {prodUID}, "status": {"down,disabled"}}, 2},
		{"label and type", url.Values{"labels": {"env:prod"}, "type": {"tcp,dns"}}, 1},
		{"matches nothing", url.Values{"q": {"no-such-check"}}, 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			listQuery := url.Values{"limit": {"100"}}
			for key, values := range tc.query {
				listQuery[key] = values
			}

			code, body := getJSON(t, router, base+"?"+listQuery.Encode())
			r.Equal(http.StatusOK, code, string(body))

			var list checks.ListChecksResponse
			r.NoError(json.Unmarshal(body, &list))

			code, body = getJSON(t, router, base+"/stats?"+tc.query.Encode())
			r.Equal(http.StatusOK, code, string(body))

			var stats checks.CheckStatsResponse
			r.NoError(json.Unmarshal(body, &stats))

			r.Equal(tc.total, stats.Total)
			r.Equal(int(list.Pagination.Total), stats.Total, "stats total = list total")

			byStatus := map[string]int{}
			enabled, disabled := 0, 0
			uids := make([]string, 0, len(list.Data))

			for idx := range list.Data {
				check := &list.Data[idx]
				byStatus[check.Status]++
				uids = append(uids, check.UID)

				if check.Enabled == nil || *check.Enabled {
					enabled++
				} else {
					disabled++
				}
			}

			r.Equal(enabled, stats.Enabled)
			r.Equal(disabled, stats.Disabled)

			for status, count := range stats.ByStatus {
				r.Equal(byStatus[status], count, status)
			}

			counts, err := dbSvc.GetChecksAvailability(t.Context(), org.UID, uids, time.Now().UTC(),
				[]time.Duration{24 * time.Hour})
			r.NoError(err)

			if counts[0].Total == 0 {
				r.Nil(stats.Availability24h, "no matching data: null, never 100")

				return
			}

			r.NotNil(stats.Availability24h)
			r.InDelta(100*float64(counts[0].Success)/float64(counts[0].Total), *stats.Availability24h, 1e-9)
		})
	}
}

func TestGetCheckStatsFiltersMatchList(t *testing.T) {
	t.Parallel()

	svc, dbSvc, org := newStatsService(t, "stats-filters")
	runFilteredStatsMatchList(t, svc, dbSvc, org)
}

// TestGetCheckStatsNoFilterGolden pins the body of a request without any
// filter parameter: the filters of spec 2026-12-18-12 leave it byte for byte
// as it was.
func TestGetCheckStatsNoFilterGolden(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	svc, dbSvc, org := newStatsService(t, "stats-golden")

	createdAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	for idx, status := range []models.CheckStatus{models.CheckStatusUp, models.CheckStatusDown, models.CheckStatusUp} {
		check := models.NewCheck(org.UID, fmt.Sprintf("golden-%d", idx), "http")
		check.Config = models.JSONMap{"url": "https://example.com"}
		check.Status = status
		check.Enabled = idx < 2
		check.CreatedAt = createdAt.Add(time.Duration(idx) * time.Hour)
		r.NoError(dbSvc.CreateCheck(ctx, check))
	}

	code, body := getJSON(t, statsRouter(svc), "/api/v1/orgs/"+org.Slug+"/checks/stats")
	r.Equal(http.StatusOK, code)

	want := `{"total":3,"oldestEnabledCheckCreatedAt":"2026-01-02T03:04:05Z","enabled":2,"disabled":1,` +
		`"byStatus":{"created":0,"degraded":0,"down":1,"stale":0,"unknown":0,"up":2,"validating":0,"warning":0},` +
		`"down":1,"hardDown":1,"samples":0,"availability24h":null,"availability7d":null,"availability30d":null}`
	r.JSONEq(want, string(body))
	// Byte for byte, key order included.
	r.Equal([]byte(want), bytes.TrimSpace(body))
}

// TestGetCheckStatsFilterValidation answers the parameters GET /checks refuses
// with the same 400.
func TestGetCheckStatsFilterValidation(t *testing.T) {
	t.Parallel()

	svc, _, org := newStatsService(t, "stats-filter-400")
	router := statsRouter(svc)

	tooManyLabels := make([]string, 0, checkfilter.MaxLabelPairs+1)
	for idx := range checkfilter.MaxLabelPairs + 1 {
		tooManyLabels = append(tooManyLabels, fmt.Sprintf("k%d:v", idx))
	}

	tooManyTypes := strings.Repeat("http,", checkfilter.MaxTypes+1)

	for _, query := range []string{
		"status=bogus", "status=up,sideways",
		"labels=" + url.QueryEscape(strings.Join(tooManyLabels, ",")),
		"type=" + url.QueryEscape(tooManyTypes),
	} {
		code, body := getJSON(t, router, "/api/v1/orgs/"+org.Slug+"/checks/stats?"+query)
		require.Equal(t, http.StatusBadRequest, code, query)
		require.Contains(t, string(body), "VALIDATION_ERROR", query)

		listCode, _ := getJSON(t, router, "/api/v1/orgs/"+org.Slug+"/checks?"+query)
		require.Equal(t, listCode, code, "same answer as the list")
	}
}
