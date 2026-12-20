package evidencepack_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/accessreview"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/events"
	"github.com/fclairamb/solidping/server/internal/handlers/evidencepack"
	"github.com/fclairamb/solidping/server/internal/uptimereport"
)

var errDisk = errors.New("disk full")

type env struct {
	db    db.Service
	org   *models.Organization
	admin *models.User
	svc   *evidencepack.Service
}

func newEnv(t *testing.T) *env {
	t.Helper()

	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("pack-org", "Pack Org")
	require.NoError(t, dbSvc.CreateOrganization(ctx, org))

	admin := models.NewUser("admin@pack.example")
	require.NoError(t, dbSvc.CreateUser(ctx, admin))
	member := models.NewOrganizationMember(org.UID, admin.UID, models.MemberRoleAdmin)
	require.NoError(t, dbSvc.CreateOrganizationMember(ctx, member))

	svc := evidencepack.NewService(dbSvc, events.NewService(dbSvc), accessreview.NewService(dbSvc),
		uptimereport.NewBuilder(dbSvc, &config.Config{}, nil))

	return &env{db: dbSvc, org: org, admin: admin, svc: svc}
}

func (e *env) request(t *testing.T, query string, user *models.User) *http.Request {
	t.Helper()

	ctx := context.Background()
	if user != nil {
		ctx = context.WithValue(ctx, base.ContextKeyUser, user)
	}

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("org", e.org.Slug)
	ctx = context.WithValue(ctx, chi.RouteCtxKey, rctx)

	return httptest.NewRequestWithContext(ctx, http.MethodGet, "/x?"+query, nil)
}

const validQuery = "from=2026-01-01&to=2026-01-31&timezone=Europe/Paris"

func TestPrepareUnknownOrganization(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	params, err := evidencepack.ParseParams("2026-01-01", "2026-01-31", "", time.Now())
	require.NoError(t, err)

	_, err = e.svc.Prepare(t.Context(), "nope", params, e.admin)
	require.ErrorIs(t, err, evidencepack.ErrOrganizationNotFound)
}

func TestHandlerErrors(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	handler := evidencepack.NewHandler(e.svc, &config.Config{})

	rec := httptest.NewRecorder()
	require.NoError(t, handler.Get(rec, e.request(t, "from=2026-01-31&to=2026-01-01", e.admin)))
	require.Equal(t, http.StatusBadRequest, rec.Code)

	rec = httptest.NewRecorder()
	require.NoError(t, handler.Get(rec, e.request(t, validQuery, nil)))
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	ghost := models.NewUser("ghost@pack.example")
	req := e.request(t, validQuery, ghost)

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("org", "no-such-org")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	rec = httptest.NewRecorder()
	require.NoError(t, handler.Get(rec, req))
	require.Equal(t, http.StatusNotFound, rec.Code)
}

func TestHandlerStreamsAnEmptyOrganization(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	handler := evidencepack.NewHandler(e.svc, &config.Config{})

	rec := httptest.NewRecorder()
	require.NoError(t, handler.Get(rec, e.request(t, validQuery, e.admin)))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, `attachment; filename="solidping-evidence-pack-org-2026-01-01-2026-01-31.zip"`,
		rec.Header().Get("Content-Disposition"))

	reader, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	require.NoError(t, err)

	names := make([]string, 0, len(reader.File))
	for _, file := range reader.File {
		names = append(names, file.Name)
	}

	require.Equal(t, "manifest.json", names[len(names)-1], "the manifest is written last")
	require.Contains(t, names, "incidents.csv")
	require.NotContains(t, names, "postmortems/", "no post-mortem, no file")
}

// failingWriter accepts a few bytes then fails, like a client that went away.
type failingWriter struct {
	header http.Header
	left   int
}

func (f *failingWriter) Header() http.Header { return f.header }
func (f *failingWriter) WriteHeader(int)     {}

func (f *failingWriter) Write(data []byte) (int, error) {
	if f.left <= 0 {
		return 0, errDisk
	}

	f.left -= len(data)

	return len(data), nil
}

func TestWriteFailureAbortsTheResponse(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	handler := evidencepack.NewHandler(e.svc, &config.Config{})

	writer := &failingWriter{header: http.Header{}, left: 100}
	require.PanicsWithValue(t, http.ErrAbortHandler, func() {
		_ = handler.Get(writer, e.request(t, validQuery, e.admin))
	})

	params, err := evidencepack.ParseParams("2026-01-01", "2026-01-31", "", time.Now())
	require.NoError(t, err)

	pack, err := e.svc.Prepare(t.Context(), e.org.Slug, params, e.admin)
	require.NoError(t, err)
	require.Error(t, e.svc.Write(t.Context(), &failingWriter{header: http.Header{}}, pack))
}

func TestInventoryChangesAndWindows(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	ctx := t.Context()
	now := time.Now().UTC()
	past := now.AddDate(0, -3, 0)

	policy := models.NewEscalationPolicy(e.org.UID, "Primary on-call")
	require.NoError(t, e.db.CreateEscalationPolicy(ctx, policy))

	group := models.NewCheckGroup(e.org.UID, "Payments", "payments")
	require.NoError(t, e.db.CreateCheckGroup(ctx, group))

	channel := models.NewIntegration(e.org.UID, models.ConnectionTypeWebhook, "Pager webhook")
	require.NoError(t, e.db.CreateChannel(ctx, channel))

	check := models.NewCheck(e.org.UID, "api", "http")
	check.Config = models.JSONMap{"url": "https://api.example.com/health"}
	check.EscalationPolicyUID = &policy.UID
	check.Regions = []string{"eu", "us"}
	require.NoError(t, e.db.CreateCheck(ctx, check))
	require.NoError(t, e.db.CreateCheckConnection(ctx, models.NewCheckConnection(check.UID, channel.UID, e.org.UID)))

	label, err := e.db.GetOrCreateLabel(ctx, e.org.UID, "env", "prod")
	require.NoError(t, err)
	require.NoError(t, e.db.SetCheckLabels(ctx, check.UID, []string{label.UID}))

	// A window of the whole org, a recurring window of a group, one long gone.
	orgWide := models.NewMaintenanceWindow(e.org.UID, "Org-wide freeze", now.Add(-time.Hour), now.Add(time.Hour))
	require.NoError(t, e.db.CreateMaintenanceWindow(ctx, orgWide))

	recurring := models.NewMaintenanceWindow(e.org.UID, "Weekly patching", past, past.Add(time.Hour))
	recurring.Recurrence = "weekly"
	require.NoError(t, e.db.CreateMaintenanceWindow(ctx, recurring))
	require.NoError(t, e.db.SetMaintenanceWindowChecks(ctx, recurring.UID, nil, []string{group.UID}))

	ended := models.NewMaintenanceWindow(e.org.UID, "Old window", past, past.Add(time.Hour))
	recurrenceEnd := now.AddDate(0, -2, 0)
	ended.Recurrence = "weekly"
	ended.RecurrenceEnd = &recurrenceEnd
	require.NoError(t, e.db.CreateMaintenanceWindow(ctx, ended))

	bounded := models.NewMaintenanceWindow(e.org.UID, "Bounded", past, past.Add(time.Hour))
	require.NoError(t, e.db.CreateMaintenanceWindow(ctx, bounded))

	// A post-mortem-less active incident, an open one with no title.
	incident := models.NewIncident(e.org.UID, check.UID, now.Add(-2*time.Hour), "")
	incident.Title = nil
	incident.Details = models.JSONMap{"severity": "sev-1"}
	require.NoError(t, e.db.CreateIncident(ctx, incident))

	time.Sleep(1100 * time.Millisecond)

	params, err := evidencepack.ParseParams(
		now.AddDate(0, 0, -7).Format(time.DateOnly), now.AddDate(0, 0, 1).Format(time.DateOnly), "", now.Add(2*time.Second))
	require.NoError(t, err)

	pack, err := e.svc.Prepare(ctx, e.org.Slug, params, e.admin)
	require.NoError(t, err)

	var out bytes.Buffer
	require.NoError(t, e.svc.Write(ctx, &out, pack))

	reader, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	require.NoError(t, err)

	contents := map[string]string{}

	for _, file := range reader.File {
		handle, openErr := file.Open()
		require.NoError(t, openErr)

		var buf bytes.Buffer
		_, _ = buf.ReadFrom(handle)
		_ = handle.Close()

		contents[file.Name] = buf.String()
	}

	inventory := contents["inventory.csv"]
	require.Contains(t, inventory, "api,http,https://api.example.com/health,")
	require.Contains(t, inventory, "eu;us,env:prod,true,Primary on-call,Pager webhook")

	changes := contents["changes.csv"]
	require.Contains(t, changes, "organization,Org-wide freeze")
	require.Contains(t, changes, "group:Payments,Weekly patching")
	require.NotContains(t, changes, "Old window")
	require.NotContains(t, changes, "Bounded")
	require.Contains(t, changes, "check_version,")

	incidents := contents["incidents.csv"]
	require.Contains(t, incidents, "sev-1,active,")
	require.Contains(t, contents["incidents.html"], "Incident #")
	require.Contains(t, contents["incidents.html"], "no sample")
}

func unzipAll(t *testing.T, raw []byte) map[string]string {
	t.Helper()

	reader, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	require.NoError(t, err)

	contents := map[string]string{}

	for _, file := range reader.File {
		handle, openErr := file.Open()
		require.NoError(t, openErr)

		var buf bytes.Buffer
		_, _ = buf.ReadFrom(handle)
		_ = handle.Close()

		contents[file.Name] = buf.String()
	}

	return contents
}

// TestIncidentsPagesActorsAndPostmortems: more incidents than one page, the
// actors named by email (or as recorded when they are not users), the
// timeline and the post-mortem, the insights line.
func TestIncidentsPagesActorsAndPostmortems(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	ctx := t.Context()
	now := time.Now().UTC()

	check := models.NewCheck(e.org.UID, "api", "http")
	require.NoError(t, e.db.CreateCheck(ctx, check))

	// 205 incidents: the listing needs a second page.
	for i := range 205 {
		incident := models.NewIncident(e.org.UID, check.UID, now.Add(-time.Duration(i+10)*time.Minute), "bulk")
		require.NoError(t, e.db.CreateIncident(ctx, incident))
	}

	incident := models.NewIncident(e.org.UID, check.UID, now.Add(-6*time.Hour), "Checkout down")
	require.NoError(t, e.db.CreateIncident(ctx, incident))

	acked, resolved, marker := now.Add(-5*time.Hour), now.Add(-4*time.Hour), "auto"
	state := models.IncidentStateResolved
	postmortem := "## Summary\n\n[the runbook](https://runbook.example/x) and <b>raw html</b> " +
		"and [bad](javascript:alert(1))\n"
	require.NoError(t, e.db.UpdateIncident(ctx, incident.UID, &models.IncidentUpdate{
		State: &state, AcknowledgedAt: &acked, AcknowledgedBy: &e.admin.UID, ResolvedAt: &resolved, ResolvedBy: &marker,
		Postmortem: &postmortem, PostmortemUpdatedAt: &resolved, PostmortemUpdatedBy: &e.admin.UID,
	}))

	event := models.NewEvent(e.org.UID, models.EventTypeIncidentAcknowledged, models.ActorTypeUser)
	event.IncidentUID = &incident.UID
	event.ActorUID = &e.admin.UID
	require.NoError(t, e.db.CreateEvent(ctx, event))

	// A check edited after its creation: two versions, both in the period.
	name := "API renamed"
	require.NoError(t, e.db.UpdateCheck(ctx, check.UID, &models.CheckUpdate{Name: &name}))

	time.Sleep(1100 * time.Millisecond)

	// The export ends at the instant passed here: take it after the edit, not
	// from the test's start (206 inserts under -race outlast a fixed margin).
	params, err := evidencepack.ParseParams(
		now.AddDate(0, 0, -1).Format(time.DateOnly), now.AddDate(0, 0, 1).Format(time.DateOnly), "",
		time.Now().UTC().Add(time.Second))
	require.NoError(t, err)

	pack, err := e.svc.Prepare(ctx, e.org.Slug, params, e.admin)
	require.NoError(t, err)

	var out bytes.Buffer
	require.NoError(t, e.svc.Write(ctx, &out, pack))

	files := unzipAll(t, out.Bytes())

	require.Equal(t, 206+1, strings.Count(files["incidents.csv"], "\n"), "header and every incident")
	require.Contains(t, files["incidents.csv"], "admin@pack.example")
	require.Contains(t, files["incidents.csv"], ",auto,")

	html := files["incidents.html"]
	require.Contains(t, html, "Checkout down")
	require.Contains(t, html, "incident.acknowledged")
	require.Contains(t, html, "median")
	require.Contains(t, html, `href="https://runbook.example/x"`)
	require.NotContains(t, html, "<b>raw html</b>")
	require.NotContains(t, html, "javascript:")

	require.Contains(t, files["postmortems/"+incident.UID+".md"], "Last edited by: admin@pack.example")
	require.Equal(t, 2, strings.Count(files["changes.csv"], "check_version,"), "creation and edit")
}
