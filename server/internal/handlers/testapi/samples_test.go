package testapi

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

var (
	errInjectedCheckFailure  = errors.New("injected check failure")
	errInjectedResultFailure = errors.New("injected result failure")
)

type failingCheckDB struct {
	db.Service
}

func (failingCheckDB) CreateCheck(context.Context, *models.Check) error {
	return errInjectedCheckFailure
}

type failingResultDB struct {
	db.Service
}

func (failingResultDB) CreateResult(context.Context, *models.Result) error {
	return errInjectedResultFailure
}

func postSamples(t *testing.T, handler *Handler, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/test/checks/samples",
		bytes.NewReader([]byte(body)))
	w := httptest.NewRecorder()

	router := httpx.New()
	router.POST("/api/v1/test/checks/samples", handler.CreateSampleChecks)
	router.ServeHTTP(w, req)

	return w
}

func TestCreateSampleChecks(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	handler, dbSvc := newUsersHandler(t, nil)

	org := models.NewOrganization("default", "Default")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	w := postSamples(t, handler, `{"org": "default", "samples": [
		{"slug": "sample-pending", "name": "Pending", "type": "http",
		 "config": {"url": "https://acme.com"}, "sampleState": "pending"},
		{"slug": "sample-unavailable", "type": "http", "sampleState": "unavailable",
		 "error": "dial tcp: lookup acme.com: no such host"}
	]}`)
	r.Equal(http.StatusCreated, w.Code, w.Body.String())

	checks, _, err := dbSvc.ListChecks(ctx, org.UID, nil)
	r.NoError(err)
	r.Len(checks, 2)

	for _, check := range checks {
		switch *check.Slug {
		case "sample-pending":
			r.True(check.Enabled)
			r.Equal(models.SampleStatePending, *check.SampleState)
			r.Equal("Pending", *check.Name)
		case "sample-unavailable":
			r.False(check.Enabled)
			r.Equal(models.SampleStateUnavailable, *check.SampleState)

			results, listErr := dbSvc.ListResults(ctx, &models.ListResultsFilter{
				OrganizationUID: org.UID, CheckUIDs: []string{check.UID}, Limit: 10,
			})
			r.NoError(listErr)
			var errTexts []any
			for _, result := range results.Results {
				if result.Output != nil && result.Output["error"] != nil {
					errTexts = append(errTexts, result.Output["error"])
				}
			}

			r.Equal([]any{"dial tcp: lookup acme.com: no such host"}, errTexts)
		}
	}
}

func TestCreateSampleChecksRejects(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	handler, dbSvc := newUsersHandler(t, nil)
	r.NoError(dbSvc.CreateOrganization(t.Context(), models.NewOrganization("test", "Test")))

	r.Equal(http.StatusBadRequest, postSamples(t, handler, `{`).Code)
	r.Equal(http.StatusNotFound, postSamples(t, handler, `{"org": "nope", "samples": []}`).Code)
	r.Equal(http.StatusBadRequest,
		postSamples(t, handler, `{"samples": [{"slug": "x", "type": "http", "sampleState": "maybe"}]}`).Code)
	r.Equal(http.StatusCreated, postSamples(t, handler, `{"samples": []}`).Code, "org defaults to test")
}

func TestCreateSampleChecksStoreFailures(t *testing.T) {
	t.Parallel()

	for name, wrap := range map[string]func(db.Service) db.Service{
		"check":  func(svc db.Service) db.Service { return failingCheckDB{svc} },
		"result": func(svc db.Service) db.Service { return failingResultDB{svc} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			handler, dbSvc := newUsersHandler(t, wrap)
			require.NoError(t, dbSvc.CreateOrganization(t.Context(), models.NewOrganization("test", "Test")))

			w := postSamples(t, handler,
				`{"samples": [{"type": "http", "sampleState": "unavailable", "error": "boom", "slug": "xyz"}]}`)
			require.GreaterOrEqual(t, w.Code, http.StatusInternalServerError)
		})
	}
}
