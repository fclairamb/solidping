package regions_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	regionshandler "github.com/fclairamb/solidping/server/internal/handlers/regions"
)

// TestOrgDefaultRegionsHandler covers GET/PUT /orgs/:org/regions/defaults
// (spec 2026-12-14-01): set, refuse an unknown region, clear.
func TestOrgDefaultRegionsHandler(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc, _, org := newRegionAPI(t)
	handler := regionshandler.NewHandler(svc, &config.Config{})

	call := func(method, body string) (int, regionshandler.OrgDefaultRegionsResponse) {
		routeCtx := chi.NewRouteContext()
		routeCtx.URLParams.Add("org", org.Slug)
		ctx := context.WithValue(t.Context(), chi.RouteCtxKey, routeCtx)
		req := httptest.NewRequestWithContext(ctx, method, "/", strings.NewReader(body))
		rec := httptest.NewRecorder()

		if method == http.MethodGet {
			r.NoError(handler.GetOrgDefaultRegions(rec, req))
		} else {
			r.NoError(handler.SetOrgDefaultRegions(rec, req))
		}

		var out regionshandler.OrgDefaultRegionsResponse
		if rec.Code == http.StatusOK {
			r.NoError(json.Unmarshal(rec.Body.Bytes(), &out))
		}

		return rec.Code, out
	}

	code, out := call(http.MethodGet, "")
	r.Equal(http.StatusOK, code)
	r.Empty(out.Regions)
	r.NotEmpty(out.Inherited)

	code, _ = call(http.MethodPut, "{")
	r.Equal(http.StatusUnprocessableEntity, code)

	code, _ = call(http.MethodPut, `{"regions":["nowhere"]}`)
	r.Equal(http.StatusUnprocessableEntity, code)

	code, out = call(http.MethodPut, `{"regions":["eu"]}`)
	r.Equal(http.StatusOK, code)
	r.Equal([]string{"eu"}, out.Regions)

	code, out = call(http.MethodPut, `{"regions":[]}`)
	r.Equal(http.StatusOK, code)
	r.Empty(out.Regions)
}
