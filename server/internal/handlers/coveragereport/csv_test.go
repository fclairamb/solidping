package coveragereport

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/evidencepack"
	"github.com/fclairamb/solidping/server/internal/monitoringcoverage"
)

var errBrokenPipe = errors.New("broken pipe")

// failingWriter accepts the headers and fails every body write.
type failingWriter struct {
	*httptest.ResponseRecorder
}

func (f failingWriter) Write([]byte) (int, error) { return 0, errBrokenPipe }

func request(t *testing.T, orgSlug, query string) *http.Request {
	t.Helper()

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("org", orgSlug)

	return httptest.NewRequestWithContext(
		context.WithValue(t.Context(), chi.RouteCtxKey, rctx), http.MethodGet, "/x?"+query, nil)
}

// TestGetCSV: ?format=csv returns text/csv with the same bytes as the
// coverage.csv writer of the evidence pack for the same period and clock.
func TestGetCSV(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	svc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(svc.Initialize(ctx))
	t.Cleanup(func() { _ = svc.Close() })

	org := models.NewOrganization("acme", "Acme")
	r.NoError(svc.CreateOrganization(ctx, org))

	for _, slug := range []string{"api", "=SUM(A1)"} {
		r.NoError(svc.CreateCheck(ctx, models.NewCheck(org.UID, slug, "http")))
	}

	now := time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	service := NewService(svc)
	service.now = func() time.Time { return now }
	handler := NewHandler(service, &config.Config{})

	rec := httptest.NewRecorder()
	r.NoError(handler.Get(rec, request(t, org.Slug, "from=2026-01-01&to=2026-02-01&format=csv")))
	r.Equal(http.StatusOK, rec.Code)
	r.Equal("text/csv; charset=utf-8", rec.Header().Get("Content-Type"))
	r.Equal(`attachment; filename="solidping-coverage-acme-2026-01-01-2026-02-01.csv"`,
		rec.Header().Get("Content-Disposition"))

	report, err := monitoringcoverage.Build(ctx, svc, org.UID, monitoringcoverage.Period{
		From: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC),
	}, now)
	r.NoError(err)

	var expected bytes.Buffer
	r.NoError(evidencepack.WriteCoverageCSV(&expected, report))
	r.Equal(expected.String(), rec.Body.String())

	records, err := csv.NewReader(bytes.NewReader(rec.Body.Bytes())).ReadAll()
	r.NoError(err)
	r.Equal([]string{"kind", "subject_uid", "subject_name", "status", "detail", "from", "to", "seconds", "actor"},
		records[0])
	r.Len(records, 3)
	r.NotContains(rec.Body.String(), "\n=SUM", "formula cells are neutralized")

	// An unknown format is refused.
	rec = httptest.NewRecorder()
	r.NoError(handler.Get(rec, request(t, org.Slug, "format=xlsx")))
	r.Equal(http.StatusBadRequest, rec.Code)

	// A client that goes away mid-file: logged, the handler returns cleanly.
	broken := failingWriter{ResponseRecorder: httptest.NewRecorder()}
	r.NoError(handler.Get(broken, request(t, org.Slug, "format=csv")))
	r.Equal(http.StatusOK, broken.Code)

	// The writer reports a failing destination.
	r.ErrorIs(evidencepack.WriteCoverageCSV(failingWriter{}, report), errBrokenPipe)
}
