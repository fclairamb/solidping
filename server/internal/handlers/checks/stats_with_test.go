package checks_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

func statsCountKeys() []string {
	return []string{
		"total", "enabled", "disabled", "byStatus", "down", "hardDown", "samples", "oldestEnabledCheckCreatedAt",
	}
}

func statsAvailabilityKeys() []string {
	return []string{"availability24h", "availability7d", "availability30d"}
}

func TestParseCheckStatsWith(t *testing.T) {
	t.Parallel()

	tests := []struct {
		raw     string
		want    checks.CheckStatsParts
		wantErr bool
	}{
		{raw: "", want: checks.AllCheckStatsParts()},
		{raw: " , ", want: checks.AllCheckStatsParts()},
		{raw: "counts", want: checks.CheckStatsParts{Counts: true}},
		{raw: "availability", want: checks.CheckStatsParts{Availability: true}},
		{raw: "counts, availability", want: checks.AllCheckStatsParts()},
		{raw: "counts,bogus", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			got, err := checks.ParseCheckStatsWith(tt.raw)
			if tt.wantErr {
				r.ErrorIs(err, checks.ErrInvalidCheckStatsWith)

				return
			}

			r.NoError(err)
			r.Equal(tt.want, got)
		})
	}
}

// TestGetCheckStatsWith pins the staged loading contract of
// fclairamb/solidping-business#140 on the HTTP surface: `with` narrows the
// JSON to the requested parts' keys, and no `with` keeps every key.
func TestGetCheckStatsWith(t *testing.T) {
	t.Parallel()

	svc, dbSvc, org := newStatsService(t, "stats-with")
	seedStatsChecks(t.Context(), t, dbSvc, org.UID, []statsFixture{
		{status: models.CheckStatusUp, enabled: true},
		{status: models.CheckStatusDown, enabled: true},
	})

	handler := checks.NewHandler(svc, &config.Config{})
	router := httpx.New()
	router.NewGroup("/api/v1/orgs/:org/checks").GET("/stats", handler.GetCheckStats)

	get := func(t *testing.T, query string) (int, map[string]json.RawMessage) {
		t.Helper()

		req := httptest.NewRequestWithContext(
			t.Context(), http.MethodGet, "/api/v1/orgs/"+org.Slug+"/checks/stats"+query, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		var raw map[string]json.RawMessage

		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &raw), rec.Body.String())

		return rec.Code, raw
	}

	cases := []struct {
		name       string
		query      string
		wantCounts bool
		wantAvail  bool
	}{
		{name: "no with returns everything", query: "", wantCounts: true, wantAvail: true},
		{name: "counts only", query: "?with=counts", wantCounts: true},
		{name: "availability only", query: "?with=availability", wantAvail: true},
		{name: "both", query: "?with=counts,availability", wantCounts: true, wantAvail: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			code, raw := get(t, tc.query)
			r.Equal(http.StatusOK, code)

			for _, key := range statsCountKeys() {
				if tc.wantCounts {
					r.Contains(raw, key)
				} else {
					r.NotContains(raw, key)
				}
			}

			for _, key := range statsAvailabilityKeys() {
				if tc.wantAvail {
					r.Contains(raw, key)
				} else {
					r.NotContains(raw, key)
				}
			}

			r.Len(raw, map[bool]int{true: len(statsCountKeys())}[tc.wantCounts]+
				map[bool]int{true: len(statsAvailabilityKeys())}[tc.wantAvail],
				"no key outside the requested parts")

			if tc.wantCounts {
				r.JSONEq("2", string(raw["total"]))
				r.JSONEq("1", string(raw["down"]))
			}

			if tc.wantAvail {
				r.JSONEq("null", string(raw["availability24h"]), "no results yet: no data, not 100")
			}
		})
	}

	t.Run("unknown token is a validation error", func(t *testing.T) {
		t.Parallel()

		code, raw := get(t, "?with=bogus")
		require.Equal(t, http.StatusUnprocessableEntity, code)
		require.JSONEq(t, `"VALIDATION_ERROR"`, string(raw["code"]))
	})
}
