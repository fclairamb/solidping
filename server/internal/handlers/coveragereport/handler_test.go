package coveragereport

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
)

var errInjected = errors.New("injected database failure")

type failingChecks struct {
	db.Service
}

func (f *failingChecks) ListChecks(
	context.Context, string, *models.ListChecksFilter,
) ([]*models.Check, int64, error) {
	return nil, 0, errInjected
}

func get(t *testing.T, handler *Handler, orgSlug string) int {
	t.Helper()

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("org", orgSlug)

	req := httptest.NewRequestWithContext(
		context.WithValue(t.Context(), chi.RouteCtxKey, rctx), http.MethodGet, "/x", nil)
	rec := httptest.NewRecorder()

	require.NoError(t, handler.Get(rec, req))

	return rec.Code
}

// TestGetFailures: an unknown organization is a 404, a failing read a 500.
func TestGetFailures(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	svc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, svc.Initialize(ctx))
	t.Cleanup(func() { _ = svc.Close() })

	org := models.NewOrganization("acme", "Acme")
	require.NoError(t, svc.CreateOrganization(ctx, org))

	require.Equal(t, http.StatusNotFound, get(t, NewHandler(NewService(svc), &config.Config{}), "nope"))
	require.Equal(t, http.StatusOK, get(t, NewHandler(NewService(svc), &config.Config{}), org.Slug))
	require.Equal(t, http.StatusInternalServerError,
		get(t, NewHandler(NewService(&failingChecks{Service: svc}), &config.Config{}), org.Slug))
}
