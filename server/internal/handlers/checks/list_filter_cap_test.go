package checks_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkfilter"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	entcore "github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

// labelPairs builds count distinct `key-N:val-N` pairs, comma-separated.
func labelPairs(count int) string {
	pairs := make([]string, count)
	for idx := range pairs {
		pairs[idx] = fmt.Sprintf("key-%d:val-%d", idx, idx)
	}

	return strings.Join(pairs, ",")
}

// TestListChecksCapsLabelAndTypeFilters: `labels` over MaxLabelPairs and `type`
// over MaxTypes answer 400 VALIDATION_ERROR on the list and export endpoints,
// while a filter at the cap still filters as before.
func TestListChecksCapsLabelAndTypeFilters(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("label-cap", "Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	entSvc := entcore.NewService(dbSvc, entcore.DefaultsFor(config.DeploymentModeSelfHosted), 0)
	svc := checks.NewService(dbSvc, notifier.NewLocalEventNotifier(), disabledCreds(t), entSvc)
	handler := checks.NewHandler(svc, &config.Config{})

	// One check carries all MaxLabelPairs labels, the other only the first.
	full := make(map[string]string, checkfilter.MaxLabelPairs)
	for idx := range checkfilter.MaxLabelPairs {
		full[fmt.Sprintf("key-%d", idx)] = fmt.Sprintf("val-%d", idx)
	}

	for slug, labels := range map[string]map[string]string{
		"all-labels": full,
		"one-label":  {"key-0": "val-0"},
	} {
		_, err := svc.CreateCheck(ctx, org.Slug, checks.CreateCheckRequest{
			Slug: slug, Type: "http", Config: map[string]any{"url": "https://acme.com/" + slug},
			Labels: labels,
		})
		r.NoError(err)
	}

	router := httpx.New()
	group := router.NewGroup("/api/v1/orgs/:org/checks")
	group.GET("", handler.ListChecks)
	group.GET("/export", handler.ExportChecks)

	get := func(path string, query url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet,
			"/api/v1/orgs/"+org.Slug+"/checks"+path+"?"+query.Encode(), http.NoBody)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		return rec
	}

	requireValidationError := func(rec *httptest.ResponseRecorder, param string) {
		t.Helper()
		r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())

		var body struct {
			Code string `json:"code"`
		}
		r.NoError(json.Unmarshal(rec.Body.Bytes(), &body))
		r.Equal(string(base.ErrorCodeValidationError), body.Code)
		r.Contains(rec.Body.String(), param)
	}

	// At the cap: 200, and only the check carrying every label matches.
	rec := get("", url.Values{"labels": {labelPairs(checkfilter.MaxLabelPairs)}})
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())

	var list struct {
		Data []struct {
			Slug string `json:"slug"`
		} `json:"data"`
	}
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &list))
	r.Len(list.Data, 1)
	r.Equal("all-labels", list.Data[0].Slug)

	// One pair over the cap is refused before any query runs.
	over := url.Values{"labels": {labelPairs(checkfilter.MaxLabelPairs + 1)}}
	requireValidationError(get("", over), "labels")
	requireValidationError(get("/export", over), "labels")

	// The type list: at the cap is fine, one over is refused.
	types := strings.Repeat("http,", checkfilter.MaxTypes-1) + "http"
	r.Equal(http.StatusOK, get("", url.Values{"type": {types}}).Code)
	requireValidationError(get("", url.Values{"type": {types + ",tcp"}}), "type")
}
