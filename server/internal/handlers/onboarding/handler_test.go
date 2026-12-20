package onboarding

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
)

func serve(t *testing.T, store Store, orgSlug string, claims *auth.Claims) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet,
		"/api/v1/orgs/"+orgSlug+"/onboarding", nil)

	routeCtx := chi.NewRouteContext()
	routeCtx.URLParams.Add("org", orgSlug)
	ctx := context.WithValue(req.Context(), chi.RouteCtxKey, routeCtx)

	if claims != nil {
		ctx = context.WithValue(ctx, base.ContextKeyClaims, claims)
	}

	rec := httptest.NewRecorder()
	handler := NewHandler(NewService(store), &config.Config{})
	_ = handler.GetProgress(rec, req.WithContext(ctx))

	return rec
}

func TestHandlerAnswersTheProgress(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	f := newFixture(t)
	f.addCheck("web", false)

	rec := serve(t, f.db, f.org.Slug, &auth.Claims{Role: "viewer"})
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())

	var progress Progress
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &progress))
	r.Equal(1, progress.DoneCount)
	r.Equal(5, progress.TotalCount)
	r.Equal(StepCheck, progress.Steps[0].ID)
	r.True(progress.Steps[0].Done)
}

func TestHandlerWithoutClaims(t *testing.T) {
	t.Parallel()
	f := newFixture(t)

	rec := serve(t, f.db, f.org.Slug, nil)
	require.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestHandlerUnknownOrganization(t *testing.T) {
	t.Parallel()
	f := newFixture(t)

	rec := serve(t, f.db, "nope", &auth.Claims{Role: "admin"})
	require.Equal(t, http.StatusNotFound, rec.Code)
}

func TestHandlerStoreError(t *testing.T) {
	t.Parallel()
	f := newFixture(t)

	rec := serve(t, &failingStore{Store: f.db, failOn: "pages"}, f.org.Slug, &auth.Claims{Role: "admin"})
	require.Equal(t, http.StatusInternalServerError, rec.Code)
}
