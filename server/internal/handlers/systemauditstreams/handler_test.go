package systemauditstreams

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
)

var errDatabaseDown = errors.New("database down")

// brokenDB fails the calls the handler makes, on top of a real database.
type brokenDB struct {
	db.Service

	failList, failGet, failUpdate bool
}

func (b *brokenDB) ListSystemAuditStreams(ctx context.Context) ([]*models.AuditStream, error) {
	if b.failList {
		return nil, errDatabaseDown
	}

	return b.Service.ListSystemAuditStreams(ctx)
}

func (b *brokenDB) GetAuditStreamBySystemSink(ctx context.Context, sink string) (*models.AuditStream, error) {
	if b.failGet {
		return nil, errDatabaseDown
	}

	return b.Service.GetAuditStreamBySystemSink(ctx, sink)
}

func (b *brokenDB) UpdateAuditStreamConfig(
	ctx context.Context, uid string, update *models.AuditStreamConfigUpdate,
) error {
	if b.failUpdate {
		return errDatabaseDown
	}

	return b.Service.UpdateAuditStreamConfig(ctx, uid, update)
}

func newDB(t *testing.T) *brokenDB {
	t.Helper()

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbSvc.Initialize(t.Context()))
	t.Cleanup(func() { _ = dbSvc.Close() })

	return &brokenDB{Service: dbSvc}
}

func serve(t *testing.T, handler *Handler, method, sink string) *httptest.ResponseRecorder {
	t.Helper()

	router := chi.NewRouter()
	router.Get("/audit-streams", func(w http.ResponseWriter, r *http.Request) { _ = handler.List(w, r) })
	router.Post("/audit-streams/{sink}/retry", func(w http.ResponseWriter, r *http.Request) { _ = handler.Retry(w, r) })

	path := "/audit-streams"
	if sink != "" {
		path += "/" + sink + "/retry"
	}

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, path, nil))

	return rec
}

// A database error is a 500, on both routes.
func TestHandlerDatabaseErrors(t *testing.T) {
	t.Parallel()

	dbSvc := newDB(t)
	handler := NewHandler(NewService(dbSvc), &config.Config{})

	dbSvc.failList = true
	require.Equal(t, http.StatusInternalServerError, serve(t, handler, http.MethodGet, "").Code)

	dbSvc.failGet = true
	require.Equal(t, http.StatusInternalServerError, serve(t, handler, http.MethodPost, models.SystemSinkOTLP).Code)

	dbSvc.failGet = false
	stream := models.NewSystemAuditStream(models.SystemSinkOTLP, []string{"member"}, time.Now())
	require.NoError(t, dbSvc.CreateAuditStream(t.Context(), stream))

	dbSvc.failUpdate = true
	require.Equal(t, http.StatusInternalServerError, serve(t, handler, http.MethodPost, models.SystemSinkOTLP).Code)
}

// A disabled stream is neither listed nor retried; a failing one carries its
// last error, HTTP status included; nil categories come out as [].
func TestServiceListsEnabledStreamsWithTheirError(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	must := require.New(t)
	dbSvc := newDB(t)
	svc := NewService(dbSvc)

	disabled := models.NewSystemAuditStream(models.SystemSinkSyslog, []string{"member"}, time.Now())
	disabled.Enabled = false
	must.NoError(dbSvc.CreateAuditStream(ctx, disabled))
	must.ErrorIs(svc.Retry(ctx, models.SystemSinkSyslog), ErrStreamNotFound)

	errText, status, errAt := "receiver said no", 503, time.Now().UTC()
	failing := models.NewSystemAuditStream(models.SystemSinkOTLP, nil, time.Now())
	failing.ConsecutiveFailures = 2
	failing.LastError, failing.LastErrorStatus, failing.LastErrorAt = &errText, &status, &errAt
	must.NoError(dbSvc.CreateAuditStream(ctx, failing))

	got, err := svc.List(ctx)
	must.NoError(err)
	must.Len(got, 1)
	must.Equal(models.SystemSinkOTLP, got[0].Sink)
	must.Equal([]string{}, got[0].Categories)
	must.NotNil(got[0].Status.LastError)
	must.Equal(errText, got[0].Status.LastError.Error)
	must.Equal(status, got[0].Status.LastError.HTTPStatusCode)
}
