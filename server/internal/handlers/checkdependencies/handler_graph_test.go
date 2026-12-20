package checkdependencies

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
)

// TestGraphHandler_Formats pins GET /orgs/:org/dependencies?format=…: the
// default stays JSON, mermaid answers text/plain, status=true adds the status
// classes, and an unknown format is a validation error.
func TestGraphHandler_Formats(t *testing.T) {
	t.Parallel()

	dbSvc := graphFixtureDB(t)
	org, _, _, _ := seedGraphOrg(t, dbSvc) //nolint:dogsled // only the org is needed here
	handler := NewHandler(NewService(dbSvc, DefaultCheckTimeoutFallback), &config.Config{})

	call := func(t *testing.T, query string) *httptest.ResponseRecorder {
		t.Helper()

		target := "/api/v1/orgs/" + org.Slug + "/dependencies" + query
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("org", org.Slug)
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		rec := httptest.NewRecorder()
		require.NoError(t, handler.Graph(rec, req))

		return rec
	}

	tests := []struct {
		name        string
		query       string
		status      int
		contentType string
		contains    []string
		notContains []string
	}{
		{
			name:        "default is json",
			status:      http.StatusOK,
			contentType: "application/json",
			contains:    []string{`"data"`, `"edges"`},
		},
		{
			name:        "explicit json",
			query:       "?format=json",
			status:      http.StatusOK,
			contentType: "application/json",
			contains:    []string{`"data"`},
		},
		{
			name:        "mermaid",
			query:       "?format=mermaid",
			status:      http.StatusOK,
			contentType: "text/plain",
			contains:    []string{"flowchart TD\n", "c_parent_svc --> c_child_svc"},
			notContains: []string{"classDef", "lonely"},
		},
		{
			name:        "mermaid with status and isolated checks",
			query:       "?format=mermaid&status=true&includeIsolated=true",
			status:      http.StatusOK,
			contentType: "text/plain",
			contains:    []string{"class c_parent_svc down", "class c_child_svc disabled", "c_lonely_svc["},
		},
		{
			name:        "unknown format",
			query:       "?format=dot",
			status:      http.StatusUnprocessableEntity,
			contentType: "application/json",
			contains:    []string{"VALIDATION_ERROR"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rec := call(t, tt.query)
			require.Equal(t, tt.status, rec.Code, rec.Body.String())
			require.Contains(t, rec.Header().Get("Content-Type"), tt.contentType)
			for _, want := range tt.contains {
				require.Contains(t, rec.Body.String(), want)
			}
			for _, unwanted := range tt.notContains {
				require.NotContains(t, rec.Body.String(), unwanted)
			}
		})
	}
}
