package labels_test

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
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	entcore "github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/handlers/labels"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

// TestListLabelsCapsSelectionFilter: the label counts endpoint refuses a
// `labels` selection over MaxLabelPairs and a `type` list over MaxTypes with
// 400 VALIDATION_ERROR, and still scopes the counts at the cap.
func TestListLabelsCapsSelectionFilter(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("labels-cap", "Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	creds, err := credentials.NewService(nil, nil)
	r.NoError(err)

	entSvc := entcore.NewService(dbSvc, entcore.DefaultsFor(config.DeploymentModeSelfHosted), 0)
	checksSvc := checks.NewService(dbSvc, notifier.NewLocalEventNotifier(), creds, entSvc)

	full := make(map[string]string, checkfilter.MaxLabelPairs)
	pairs := make([]string, 0, checkfilter.MaxLabelPairs+1)

	for idx := range checkfilter.MaxLabelPairs {
		full[fmt.Sprintf("key-%d", idx)] = fmt.Sprintf("val-%d", idx)
		pairs = append(pairs, fmt.Sprintf("key-%d:val-%d", idx, idx))
	}

	for slug, checkLabels := range map[string]map[string]string{
		"all-labels": full,
		"one-label":  {"key-0": "val-0"},
	} {
		_, err := checksSvc.CreateCheck(ctx, org.Slug, checks.CreateCheckRequest{
			Slug: slug, Type: "http", Config: map[string]any{"url": "https://acme.com/" + slug},
			Labels: checkLabels,
		})
		r.NoError(err)
	}

	handler := labels.NewHandler(labels.NewService(dbSvc), &config.Config{})
	router := httpx.New()
	router.NewGroup("/api/v1/orgs/:org/labels").GET("", handler.ListLabels)

	get := func(query url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet,
			"/api/v1/orgs/"+org.Slug+"/labels?"+query.Encode(), http.NoBody)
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

	// At the cap: 200, and the key counts only cover the check carrying every
	// label (key-0 is on both checks, but only one matches the selection).
	rec := get(url.Values{"labels": {strings.Join(pairs, ",")}, "q": {"key-0"}})
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())

	var resp struct {
		Data []labels.SuggestionResponse `json:"data"`
	}
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &resp))
	r.Equal([]labels.SuggestionResponse{{Value: "key-0", Count: 1}}, resp.Data)

	// One pair over the cap is refused, on the keys and on the values.
	over := append(pairs, "extra-key:val")
	requireValidationError(get(url.Values{"labels": {strings.Join(over, ",")}}), "labels")
	requireValidationError(get(url.Values{"key": {"key-0"}, "labels": {strings.Join(over, ",")}}), "labels")

	// The type list: at the cap is fine, one over is refused.
	types := strings.Repeat("http,", checkfilter.MaxTypes-1) + "http"
	r.Equal(http.StatusOK, get(url.Values{"type": {types}}).Code)
	requireValidationError(get(url.Values{"type": {types + ",tcp"}}), "type")
}
