package events_test

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/events"
)

var errBroken = errors.New("broken pipe")

const exportSince = "2026-01-01T00:00:00Z"

func (f *fixture) export(
	t *testing.T, user *models.User, query url.Values, accept string,
) *httptest.ResponseRecorder {
	t.Helper()

	h := events.NewHandler(f.svc, &config.Config{})

	ctx := audit.WithUser(t.Context(), user.UID, models.ActorTypeUser)
	ctx = context.WithValue(ctx, base.ContextKeyUser, user)

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("org", f.orgSlug)
	ctx = context.WithValue(ctx, chi.RouteCtxKey, rctx)

	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/x?"+query.Encode(), nil)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}

	rec := httptest.NewRecorder()
	require.NoError(t, h.ExportEvents(rec, req))

	return rec
}

func csvRows(t *testing.T, body string) [][]string {
	t.Helper()

	rows, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	require.NoError(t, err)

	return rows
}

func TestExportCSVAndNDJSON(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	base0 := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)

	// Seeded out of order: the export must come back oldest first.
	f.seedWithPayload(t.Context(), t, "check.updated", base0.Add(2*time.Hour), models.JSONMap{
		"target_type": "check", "target_uid": "c1", "target_name": "=cmd()",
		"changed_fields": []any{"name", "period"},
	})
	f.seedWithPayload(t.Context(), t, "member.role_changed", base0, models.JSONMap{"target_uid": "u9"})
	f.seed(t.Context(), t, "auth.login_succeeded", &f.admin.UID, base0.Add(time.Hour), "10.0.0.1")

	query := url.Values{"since": {exportSince}, "format": {"csv"}}
	rec := f.export(t, f.admin, query, "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "text/csv; charset=utf-8", rec.Header().Get("Content-Type"))
	assert.Regexp(t, `^attachment; filename="audit-log-acme-20260101-\d{8}\.csv"$`,
		rec.Header().Get("Content-Disposition"))

	rows := csvRows(t, rec.Body.String())
	require.Len(t, rows, 4)
	assert.Equal(t, "time", rows[0][0])
	assert.Equal(t, []string{"member.role_changed", "auth.login_succeeded", "check.updated"},
		[]string{rows[1][1], rows[2][1], rows[3][1]})
	assert.Equal(t, "2026-03-01T10:00:00Z", rows[1][0])
	assert.Equal(t, "member", rows[1][2])
	assert.Equal(t, "10.0.0.1", rows[2][11])
	assert.Equal(t, "Admin Person", rows[2][5])
	assert.Equal(t, "check", rows[3][7])
	assert.Equal(t, "'=cmd()", rows[3][9], "formula cell is neutralized")
	assert.Equal(t, "name;period", rows[3][10])
	assert.Contains(t, rows[3][16], `"target_uid":"c1"`)

	// NDJSON, selected by Accept.
	rec = f.export(t, f.admin, url.Values{"since": {exportSince}}, "application/x-ndjson")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/x-ndjson", rec.Header().Get("Content-Type"))

	var lines []map[string]any

	scanner := bufio.NewScanner(rec.Body)
	for scanner.Scan() {
		var line map[string]any
		require.NoError(t, json.Unmarshal(scanner.Bytes(), &line))

		lines = append(lines, line)
	}

	require.Len(t, lines, 4, "the first export recorded its own event")
	assert.Equal(t, "member.role_changed", lines[0]["eventType"])
	assert.Equal(t, "member", lines[0]["category"])

	// Accept text/csv, and format wins over Accept.
	rec = f.export(t, f.admin, url.Values{"since": {exportSince}}, "text/csv; q=1")
	assert.Equal(t, "text/csv; charset=utf-8", rec.Header().Get("Content-Type"))

	rec = f.export(t, f.admin, url.Values{"since": {exportSince}, "format": {"ndjson"}}, "text/csv")
	assert.Equal(t, "application/x-ndjson", rec.Header().Get("Content-Type"))
}

func TestExportStreamsInSeveralBatches(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	at := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)

	// Identical timestamps too: the keyset cursor must not drop or repeat rows.
	for i := range 12 {
		f.seed(t.Context(), t, "check.created", nil, at.Add(time.Duration(i/3)*time.Minute), "")
	}

	until := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	ctx := audit.WithUser(t.Context(), f.admin.UID, models.ActorTypeUser)

	var got []string

	batches := 0
	opts := &events.ExportOptions{
		Filters:   events.ListEventsOptions{Caller: events.Caller{UserUID: f.admin.UID}, Until: &until},
		Format:    events.FormatNDJSON,
		BatchSize: 5,
	}

	err := f.svc.ExportEvents(ctx, f.orgSlug, opts, func() error { return nil },
		func(batch []events.EventResponse) error {
			batches++

			for i := range batch {
				got = append(got, batch[i].UID)
			}

			return nil
		})
	require.NoError(t, err)
	assert.Equal(t, 3, batches)
	assert.Len(t, got, 12)
	assert.Len(t, uniq(got), 12)
}

func uniq(values []string) map[string]bool {
	out := map[string]bool{}
	for _, v := range values {
		out[v] = true
	}

	return out
}

func TestExportNonAdminVisibility(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	at := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)

	f.seed(t.Context(), t, "auth.login_succeeded", &f.admin.UID, at, "10.0.0.1")
	f.seed(t.Context(), t, "check.created", &f.admin.UID, at.Add(time.Minute), "10.0.0.2")

	query := url.Values{"since": {exportSince}, "until": {"2026-06-01T00:00:00Z"}, "format": {"csv"}}

	rows := csvRows(t, f.export(t, f.viewer, query, "").Body.String())
	require.Len(t, rows, 2, "auth family excluded")
	assert.Equal(t, "check.created", rows[1][1])
	assert.Empty(t, rows[1][11], "source ip blanked")
	assert.Empty(t, rows[1][12], "user agent blanked")

	// sourceIp is ignored for a non-admin (no oracle) and honored for an admin.
	query.Set("sourceIp", "10.0.0.99")
	assert.Len(t, csvRows(t, f.export(t, f.viewer, query, "").Body.String()), 2)
	assert.Len(t, csvRows(t, f.export(t, f.admin, query, "").Body.String()), 1)
}

func TestExportValidation(t *testing.T) {
	t.Parallel()

	f := newFixture(t)

	cases := map[string]url.Values{
		"no format":      {"since": {exportSince}},
		"bad format":     {"since": {exportSince}, "format": {"xml"}},
		"missing since":  {"format": {"csv"}},
		"bad since":      {"since": {"yesterday"}, "format": {"csv"}},
		"window too big": {"since": {"2024-01-01T00:00:00Z"}, "until": {"2026-01-01T00:00:00Z"}, "format": {"csv"}},
	}

	for name, query := range cases {
		rec := f.export(t, f.admin, query, "")
		assert.Equal(t, http.StatusBadRequest, rec.Code, name)
	}

	// Exactly 366 days is accepted.
	rec := f.export(t, f.admin, url.Values{
		"since": {"2025-01-01T00:00:00Z"}, "until": {"2026-01-02T00:00:00Z"}, "format": {"csv"},
	}, "")
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestExportIsAudited(t *testing.T) {
	t.Parallel()

	f := newFixture(t)

	query := url.Values{
		"since": {exportSince}, "until": {"2026-02-01T00:00:00Z"}, "format": {"csv"},
		"type": {"member,org"}, "eventType": {"member.removed"}, "actorUserUid": {f.admin.UID},
		"targetType": {"member"}, "target": {"bob"}, "sourceIp": {"10.0.0.1"},
	}
	require.Equal(t, http.StatusOK, f.export(t, f.admin, query, "").Code)

	// Non-admin: source_ip is not honored, so it is not recorded.
	require.Equal(t, http.StatusOK, f.export(t, f.viewer, query, "").Code)

	page, err := f.svc.ListEvents(t.Context(), f.orgSlug, &events.ListEventsOptions{
		EventTypes: []string{"org.audit_log.exported"}, Size: 10,
		Caller: events.Caller{UserUID: f.admin.UID},
	})
	require.NoError(t, err)
	require.Len(t, page.Data, 2)

	first, second := page.Data[1], page.Data[0] // newest first
	require.NotNil(t, first.ActorUID)
	assert.Equal(t, f.admin.UID, *first.ActorUID)
	assert.Equal(t, "csv", first.Payload["format"])
	assert.Equal(t, "2026-01-01T00:00:00Z", first.Payload["since"])
	assert.Equal(t, "2026-02-01T00:00:00Z", first.Payload["until"])
	assert.Equal(t, "member,org", first.Payload["type"])
	assert.Equal(t, "member.removed", first.Payload["event_type"])
	assert.Equal(t, f.admin.UID, first.Payload["actor_user_uid"])
	assert.Equal(t, "member", first.Payload["filter_target_type"])
	assert.Equal(t, "bob", first.Payload["target"])
	assert.Equal(t, "10.0.0.1", first.Payload["source_ip"])
	assert.NotContains(t, second.Payload, "source_ip")
}

// TestExportSkipAudit: a caller that records its own event (the evidence pack)
// asks for no org.audit_log.exported event.
func TestExportSkipAudit(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	since, until := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)

	started := false
	err := f.svc.ExportEvents(t.Context(), f.orgSlug, &events.ExportOptions{
		Filters:   events.ListEventsOptions{Since: &since, Until: &until, Caller: events.Caller{UserUID: f.admin.UID}},
		Format:    events.FormatCSV,
		SkipAudit: true,
	}, func() error { started = true; return nil }, func([]events.EventResponse) error { return nil })
	require.NoError(t, err)
	require.True(t, started)

	page, err := f.svc.ListEvents(t.Context(), f.orgSlug, &events.ListEventsOptions{
		EventTypes: []string{"org.audit_log.exported"}, Size: 10,
		Caller: events.Caller{UserUID: f.admin.UID},
	})
	require.NoError(t, err)
	require.Empty(t, page.Data)
}

func TestExportUnknownOrg(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.orgSlug = "ghost"

	rec := f.export(t, f.admin, url.Values{"since": {exportSince}, "format": {"csv"}}, "")
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

// failingWriter accepts the first writes then fails, like a client that went away.
type failingWriter struct {
	*httptest.ResponseRecorder

	left int
}

func (w *failingWriter) Write(data []byte) (int, error) {
	if w.left <= 0 {
		return 0, errBroken
	}

	w.left--

	return w.ResponseRecorder.Write(data)
}

func TestExportAbortsTheConnectionOnAMidStreamError(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.seed(t.Context(), t, "check.created", nil, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), "")

	h := events.NewHandler(f.svc, &config.Config{})
	ctx := context.WithValue(t.Context(), base.ContextKeyUser, f.admin)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("org", f.orgSlug)
	ctx = context.WithValue(ctx, chi.RouteCtxKey, rctx)

	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/x?format=ndjson&since="+exportSince, nil)
	writer := &failingWriter{ResponseRecorder: httptest.NewRecorder()}

	assert.PanicsWithValue(t, http.ErrAbortHandler, func() { _ = h.ExportEvents(writer, req) })
}

func TestExportStopsWhenTheClientIsGone(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	at := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)

	for i := range 4 {
		f.seed(t.Context(), t, "check.created", nil, at.Add(time.Duration(i)*time.Minute), "")
	}

	ctx, cancel := context.WithCancel(t.Context())
	until := at.Add(time.Hour)
	batches := 0

	err := f.svc.ExportEvents(ctx, f.orgSlug,
		&events.ExportOptions{Format: "csv", BatchSize: 2, Filters: events.ListEventsOptions{Until: &until}},
		func() error { return nil },
		func([]events.EventResponse) error {
			batches++

			cancel() // the client hung up after the first batch

			return nil
		})
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, batches)
}

func TestExportStartFailureIsReturned(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	errStart := errBroken

	err := f.svc.ExportEvents(t.Context(), f.orgSlug, &events.ExportOptions{Format: "csv"},
		func() error { return errStart }, nil)
	require.ErrorIs(t, err, errStart)
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errBroken }

func TestCSVWriterErrorsAndChangedFieldShapes(t *testing.T) {
	t.Parallel()

	_, err := events.NewCSVWriter(brokenWriter{})
	require.Error(t, err)

	var out strings.Builder

	writer, err := events.NewCSVWriter(&out)
	require.NoError(t, err)
	require.NoError(t, writer.Write([]events.EventResponse{
		{EventType: "check.updated", Payload: map[string]any{"changed_fields": []string{"a", "b"}}},
		{EventType: "check.updated", Payload: map[string]any{"changed_fields": []any{"c", 7}}},
	}))

	rows := csvRows(t, out.String())
	assert.Equal(t, "a;b", rows[1][10])
	assert.Equal(t, "c", rows[2][10])

	// A writer that fails once the header is out: the batch flush reports it.
	failing := &failAfter{left: 1}
	writer, err = events.NewCSVWriter(failing)
	require.NoError(t, err)
	require.Error(t, writer.Write([]events.EventResponse{{EventType: "x.y"}}))

	big := strings.Repeat("x", 8192)
	failing = &failAfter{left: 1}
	writer, err = events.NewCSVWriter(failing)
	require.NoError(t, err)
	require.Error(t, writer.Write([]events.EventResponse{{EventType: "x.y", Payload: map[string]any{"k": big}}}))
}

type failAfter struct{ left int }

func (w *failAfter) Write(data []byte) (int, error) {
	if w.left <= 0 {
		return 0, errBroken
	}

	w.left--

	return len(data), nil
}
