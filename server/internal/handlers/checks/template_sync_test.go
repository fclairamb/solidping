package checks_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/checkversion"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/teamaccess"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// Keeping linked checks in sync with their template (spec 2026-12-17-31).

const portTemplateSyncPG = 15994

const syncScript = "const r = http.get(env.BASE_URL); return { status: 'up' };"

// syncFixture is a template, two checks linked to it, and the template's
// organization.
type syncFixture struct {
	*templateFixture

	tmpl     checks.CheckResponse
	ref      string
	own      checks.CheckResponse // set its own BASE_URL and a secret
	plain    checks.CheckResponse // kept the template's example values
	viewer   *models.Organization // the caller is a viewer there
	stranger *models.Organization // the caller is not a member
}

func newSyncFixture(t *testing.T, dbSvc db.Service) *syncFixture {
	t.Helper()

	r := require.New(t)
	f := &syncFixture{templateFixture: newTemplateFixture(t, dbSvc)}

	f.tmpl = f.template(t, "sync-js")
	f.ref = f.org.Slug + "/" + *f.tmpl.Slug

	var err error

	f.own, err = f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{
		Template: f.ref,
		CreateCheckRequest: checks.CreateCheckRequest{
			Name: "Keycloak prod", Slug: "sync-own",
			Config: map[string]any{
				"env":     map[string]any{"BASE_URL": "https://sso.acmetech.com"},
				"secrets": map[string]any{"PASSWORD": "own-secret"},
			},
		},
	})
	r.NoError(err)

	f.plain, err = f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{
		Template:           f.ref,
		CreateCheckRequest: checks.CreateCheckRequest{Name: "Keycloak plain", Slug: "sync-plain"},
	})
	r.NoError(err)

	f.viewer = models.NewOrganization("acme-viewer", "Acme Viewer")
	r.NoError(dbSvc.CreateOrganization(t.Context(), f.viewer))
	r.NoError(dbSvc.CreateOrganizationMember(t.Context(),
		models.NewOrganizationMember(f.viewer.UID, f.user.UID, models.MemberRoleViewer)))

	f.stranger = f.other

	return f
}

// linkedElsewhere creates a check in org whose labels link it to the
// template with the given hash, the way the template endpoints write them.
func (f *syncFixture) linkedElsewhere(t *testing.T, org *models.Organization, slug, hash string) checks.CheckResponse {
	t.Helper()

	created, err := f.svc.CreateCheck(t.Context(), org.Slug, checks.CreateCheckRequest{
		Name: slug, Slug: slug, Type: "js", Period: strPtr("00:05:00"),
		Config: map[string]any{"script": syncScript, "env": map[string]any{"BASE_URL": "https://x.acmetech.com"}},
	})
	require.NoError(t, err)

	f.setLabels(t, org.UID, created.UID, map[string]string{
		models.TemplateLinkedLabelKey: f.ref, models.TemplateHashLabelKey: hash,
	})

	return created
}

func (f *syncFixture) setLabels(t *testing.T, orgUID, checkUID string, labels map[string]string) {
	t.Helper()

	uids := make([]string, 0, len(labels))

	for key, value := range labels {
		label, err := f.db.GetOrCreateLabel(t.Context(), orgUID, key, value)
		require.NoError(t, err)

		uids = append(uids, label.UID)
	}

	require.NoError(t, f.db.SetCheckLabels(t.Context(), checkUID, uids))
}

func (f *syncFixture) templateHash(t *testing.T) string {
	t.Helper()

	stored, err := f.db.GetCheck(t.Context(), f.org.UID, f.tmpl.UID)
	require.NoError(t, err)

	hash, err := checkversion.TemplateHash(checkversion.Build(stored, nil))
	require.NoError(t, err)

	return hash
}

// editTemplate changes the template's REALM and script, and its period.
func (f *syncFixture) editTemplate(t *testing.T) {
	t.Helper()

	cfg := map[string]any{
		"script": syncScript + " // v2",
		"env":    map[string]any{"BASE_URL": "https://sso.acme.com", "REALM": "master"},
	}
	period := "00:10:00"

	_, err := f.svc.UpdateCheck(f.ctx, f.org.Slug, f.tmpl.UID, &checks.UpdateCheckRequest{Config: &cfg, Period: &period})
	require.NoError(t, err)
}

func entryOf(t *testing.T, result *checks.TemplatePropagationResult, uid string) checks.TemplatePropagationEntry {
	t.Helper()

	for _, entry := range result.Checks {
		if entry.UID == uid {
			return entry
		}
	}

	require.Failf(t, "entry not found", "no entry for %s", uid)

	return checks.TemplatePropagationEntry{}
}

func statesOf(list *checks.LinkedChecksResponse) map[string]string {
	out := map[string]string{}
	for _, item := range list.Data {
		out[item.UID] = item.State
	}

	return out
}

func runTemplateSyncSuite(t *testing.T, dbSvc db.Service) {
	t.Helper()

	r := require.New(t)
	f := newSyncFixture(t, dbSvc)
	ctx := f.ctx
	oldHash := f.templateHash(t)

	viewerCheck := f.linkedElsewhere(t, f.viewer, "sync-viewer", oldHash)
	strangerCheck := f.linkedElsewhere(t, f.stranger, "sync-stranger-secret-name", oldHash)

	// Up to date at first; the stranger's check is only counted.
	list, err := f.svc.ListTemplateLinkedChecks(ctx, f.org.Slug, f.tmpl.UID)
	r.NoError(err)
	r.Equal(f.ref, list.Template)
	r.Equal(1, list.HiddenCount)
	r.Equal(map[string]string{
		f.own.UID: checks.TemplateLinkStateUpToDate, f.plain.UID: checks.TemplateLinkStateUpToDate,
		viewerCheck.UID: checks.TemplateLinkStateUpToDate,
	}, statesOf(list))
	r.NotContains(mustJSON(t, list), strangerCheck.UID)
	r.NotContains(mustJSON(t, list), "sync-stranger-secret-name")

	read, err := f.svc.GetCheck(ctx, f.org.Slug, f.own.UID, checks.GetCheckOptions{})
	r.NoError(err)
	r.Equal(checks.TemplateLinkStateUpToDate, read.TemplateSource.State)

	// The plain check changes the REALM on its own: a conflict to come.
	plainCfg := map[string]any{
		"script": syncScript, "env": map[string]any{"BASE_URL": "https://sso.acme.com", "REALM": "custom"},
	}
	_, err = f.svc.UpdateCheck(ctx, f.org.Slug, f.plain.UID, &checks.UpdateCheckRequest{Config: &plainCfg})
	r.NoError(err)

	f.editTemplate(t)
	newHash := f.templateHash(t)
	r.NotEqual(oldHash, newHash)

	list, err = f.svc.ListTemplateLinkedChecks(ctx, f.org.Slug, f.tmpl.UID)
	r.NoError(err)
	r.Equal(checks.TemplateLinkStateBehind, statesOf(list)[f.own.UID])

	read, err = f.svc.GetCheck(ctx, f.org.Slug, f.own.UID, checks.GetCheckOptions{})
	r.NoError(err)
	r.Equal(checks.TemplateLinkStateBehind, read.TemplateSource.State)

	t.Run("dry run writes nothing", func(t *testing.T) { testSyncDryRun(t, f, viewerCheck) })
	t.Run("apply merges and records an apply version", func(t *testing.T) { testSyncApply(t, f, newHash) })
	t.Run("needs review and failed", func(t *testing.T) { testSyncNeedsReviewAndFailed(t, f) })
	t.Run("access", func(t *testing.T) { testSyncAccess(t, f, viewerCheck) })
	t.Run("detach", func(t *testing.T) { testSyncDetach(t, f) })
	t.Run("template type is kept", func(t *testing.T) { testSyncTypeKept(t, f) })
}

func testSyncDryRun(t *testing.T, f *syncFixture, viewerCheck checks.CheckResponse) {
	t.Helper()

	r := require.New(t)

	before, err := f.db.ListCheckVersions(t.Context(), f.own.UID, 0)
	r.NoError(err)

	plan, err := f.svc.PropagateTemplate(f.ctx, f.org.Slug, f.tmpl.UID, nil, true)
	r.NoError(err)
	r.True(plan.DryRun)
	r.Equal(1, plan.HiddenCount)
	r.Zero(plan.Updated)

	own := entryOf(t, plan, f.own.UID)
	r.Equal(checks.TemplateActionUpdate, own.Action)
	r.Equal(checks.TemplateLinkStateBehind, own.State)
	r.Empty(own.Conflicts)
	r.Contains(own.Changes, checks.TemplateChange{Path: "config.env.REALM", From: `"main"`, To: `"master"`})
	r.Contains(own.Changes, checks.TemplateChange{Path: "period", From: "00:05:00", To: "00:10:00"})

	for _, change := range own.Changes {
		r.NotEqual("config.env.BASE_URL", change.Path, "the check's own target is kept")
		r.NotContains(change.Path, "secrets")
	}

	plain := entryOf(t, plan, f.plain.UID)
	r.Equal(checks.TemplateActionUpdate, plain.Action)
	r.Equal([]checks.TemplateConflict{{Path: "config.env.REALM", Ours: `"custom"`, Theirs: `"master"`}}, plain.Conflicts)

	viewer := entryOf(t, plan, viewerCheck.UID)
	r.Equal(checks.TemplateActionSkipped, viewer.Action)
	r.Equal(checks.TemplateReasonNoAccess, viewer.Reason)

	after, err := f.db.ListCheckVersions(t.Context(), f.own.UID, 0)
	r.NoError(err)
	r.Len(after, len(before), "a dry run records no version")

	labels, err := f.db.GetLabelsForCheck(t.Context(), f.own.UID)
	r.NoError(err)
	r.NotEqual(f.templateHash(t), checkversion.LabelMap(labels)[models.TemplateHashLabelKey])
}

func testSyncApply(t *testing.T, f *syncFixture, newHash string) {
	t.Helper()

	r := require.New(t)

	result, err := f.svc.PropagateTemplate(f.ctx, f.org.Slug, f.tmpl.UID, &checks.PropagateTemplateRequest{}, false)
	r.NoError(err)
	r.False(result.DryRun)
	r.Equal(2, result.Updated)
	r.Zero(result.Failed)
	r.Equal(checks.TemplateActionUpdated, entryOf(t, result, f.own.UID).Action)
	r.Equal(checks.TemplateLinkStateUpToDate, entryOf(t, result, f.own.UID).State)

	stored, err := f.db.GetCheck(t.Context(), f.org.UID, f.own.UID)
	r.NoError(err)

	env, _ := stored.Config["env"].(map[string]any)
	r.Equal("https://sso.acmetech.com", env["BASE_URL"], "a check that changed its own URL keeps it")
	r.Equal("master", env["REALM"])
	r.Equal(syncScript+" // v2", stored.Config["script"])
	r.Equal("00:10:00", checkversion.FormatPeriod(stored.Period))
	r.NotNil(stored.ConfigPrivate, "the check's secret stays")

	response, err := f.svc.GetCheck(f.ctx, f.org.Slug, f.own.UID, checks.GetCheckOptions{})
	r.NoError(err)
	r.Contains(response.ConfigPrivateKeys, "secrets")
	r.Equal(newHash, response.Labels[models.TemplateHashLabelKey])
	r.Equal(checks.TemplateLinkStateUpToDate, response.TemplateSource.State)

	versions, err := f.db.ListCheckVersions(t.Context(), f.own.UID, 1)
	r.NoError(err)
	r.Equal(models.CheckVersionOriginApply, versions[0].Origin)
	r.NotNil(versions[0].Reason)
	r.Equal("updated from template "+f.ref, *versions[0].Reason)

	plain, err := f.db.GetCheck(t.Context(), f.org.UID, f.plain.UID)
	r.NoError(err)

	plainEnv, _ := plain.Config["env"].(map[string]any)
	r.Equal("custom", plainEnv["REALM"], "a conflict keeps the check's value")

	// Safe to repeat: everything is up to date.
	again, err := f.svc.PropagateTemplate(f.ctx, f.org.Slug, f.tmpl.UID, nil, false)
	r.NoError(err)
	r.Zero(again.Updated)
	r.Equal(checks.TemplateActionNone, entryOf(t, again, f.own.UID).Action)
	r.Equal(checks.TemplateActionNone, entryOf(t, again, f.plain.UID).Action)
}

func testSyncNeedsReviewAndFailed(t *testing.T, f *syncFixture) {
	t.Helper()

	r := require.New(t)

	// A check whose base is gone, and one whose own config cannot take the
	// merge.
	review := f.linkedElsewhere(t, f.org, "sync-review", "no-such-hash")
	broken := f.linkedElsewhere(t, f.org, "sync-broken", f.templateHash(t))

	f.editTemplateAgain(t)

	brokenCfg := models.JSONMap{"script": "", "env": map[string]any{"BASE_URL": "https://x.acmetech.com"}}
	r.NoError(f.db.UpdateCheck(t.Context(), broken.UID, &models.CheckUpdate{Config: &brokenCfg}))

	plan, err := f.svc.PropagateTemplate(f.ctx, f.org.Slug, f.tmpl.UID, nil, true)
	r.NoError(err)

	reviewEntry := entryOf(t, plan, review.UID)
	r.Equal(checks.TemplateActionNeedsReview, reviewEntry.Action)
	r.Equal(checks.TemplateReasonBaseNotFound, reviewEntry.Reason)

	result, err := f.svc.PropagateTemplate(f.ctx, f.org.Slug, f.tmpl.UID, nil, false)
	r.NoError(err)
	r.Equal(checks.TemplateActionNeedsReview, entryOf(t, result, review.UID).Action, "only updated when listed")

	brokenEntry := entryOf(t, result, broken.UID)
	r.Equal(checks.TemplateActionFailed, brokenEntry.Action)
	r.NotEmpty(brokenEntry.Error)
	r.Equal(1, result.Failed)
	r.Equal(checks.TemplateActionUpdated, entryOf(t, result, f.own.UID).Action, "the others still apply")

	// Listed, the needs-review check takes the template, but keeps its own
	// target. Not listed, an `update` check is left alone.
	another := f.linkedElsewhere(t, f.org, "sync-unselected", "no-such-hash-either")

	listed, err := f.svc.PropagateTemplate(f.ctx, f.org.Slug, f.tmpl.UID,
		&checks.PropagateTemplateRequest{CheckUIDs: []string{review.UID}}, false)
	r.NoError(err)
	r.Equal(checks.TemplateActionUpdated, entryOf(t, listed, review.UID).Action)
	r.Equal(checks.TemplateActionNeedsReview, entryOf(t, listed, another.UID).Action)

	stored, err := f.db.GetCheck(t.Context(), f.org.UID, review.UID)
	r.NoError(err)

	env, _ := stored.Config["env"].(map[string]any)
	r.Equal("https://x.acmetech.com", env["BASE_URL"])
	r.Equal("realm-3", env["REALM"])

	// A behind check left out of checkUids is skipped as not selected.
	f.editTemplateAgain(t)

	partial, err := f.svc.PropagateTemplate(f.ctx, f.org.Slug, f.tmpl.UID,
		&checks.PropagateTemplateRequest{CheckUIDs: []string{f.plain.UID}}, false)
	r.NoError(err)
	r.Equal(checks.TemplateActionUpdated, entryOf(t, partial, f.plain.UID).Action)

	skipped := entryOf(t, partial, f.own.UID)
	r.Equal(checks.TemplateActionSkipped, skipped.Action)
	r.Equal(checks.TemplateReasonNotSelected, skipped.Reason)
}

// editTemplateAgain moves the template's REALM one step further.
func (f *syncFixture) editTemplateAgain(t *testing.T) {
	t.Helper()

	stored, err := f.db.GetCheck(t.Context(), f.org.UID, f.tmpl.UID)
	require.NoError(t, err)

	env, _ := stored.Config["env"].(map[string]any)

	realm := "realm-3"
	if env["REALM"] == realm {
		realm = "realm-4"
	}

	cfg := map[string]any{
		"script": stored.Config["script"],
		"env":    map[string]any{"BASE_URL": "https://sso.acme.com", "REALM": realm},
	}

	_, err = f.svc.UpdateCheck(f.ctx, f.org.Slug, f.tmpl.UID, &checks.UpdateCheckRequest{Config: &cfg})
	require.NoError(t, err)
}

func testSyncAccess(t *testing.T, f *syncFixture, viewerCheck checks.CheckResponse) {
	t.Helper()

	r := require.New(t)

	// The viewer's check is never written, whatever is listed.
	result, err := f.svc.PropagateTemplate(f.ctx, f.org.Slug, f.tmpl.UID,
		&checks.PropagateTemplateRequest{CheckUIDs: []string{viewerCheck.UID}}, false)
	r.NoError(err)
	r.Equal(checks.TemplateActionSkipped, entryOf(t, result, viewerCheck.UID).Action)

	stored, err := f.db.GetCheck(t.Context(), f.viewer.UID, viewerCheck.UID)
	r.NoError(err)
	r.Equal(syncScript, stored.Config["script"])
	r.NotContains(mustJSON(t, result), "sync-stranger-secret-name")

	// No edit right on the template: refused.
	_, err = f.svc.PropagateTemplate(teamaccess.WithScope(f.ctx, teamaccess.None()), f.org.Slug, f.tmpl.UID, nil, true)
	r.ErrorIs(err, teamaccess.ErrForbidden)

	// An API token never reaches another organization.
	tokenCtx := audit.WithUser(f.ctx, f.user.UID, models.ActorTypeAPIToken)
	list, err := f.svc.ListTemplateLinkedChecks(tokenCtx, f.org.Slug, f.tmpl.UID)
	r.NoError(err)
	r.Equal(2, list.HiddenCount)

	// Not a template, or missing.
	_, err = f.svc.ListTemplateLinkedChecks(f.ctx, f.org.Slug, f.own.UID)
	r.ErrorIs(err, checks.ErrTemplateNotFound)
	_, err = f.svc.PropagateTemplate(f.ctx, f.org.Slug, "missing", nil, true)
	r.ErrorIs(err, checks.ErrCheckNotFound)
	_, err = f.svc.ListTemplateLinkedChecks(f.ctx, "missing-org", f.tmpl.UID)
	r.ErrorIs(err, checks.ErrOrganizationNotFound)
}

func testSyncDetach(t *testing.T, f *syncFixture) {
	t.Helper()

	r := require.New(t)

	detached, err := f.svc.DetachTemplateLink(f.ctx, f.org.Slug, f.own.UID)
	r.NoError(err)
	r.Empty(detached.Labels[models.TemplateLinkedLabelKey])
	r.Equal(f.ref, detached.Labels[models.TemplateSourceLabelKey])
	r.NotEmpty(detached.Labels[models.TemplateHashLabelKey], "the hash label stays")
	r.Equal(checks.TemplateSourceKindSource, detached.TemplateSource.Kind)

	list, err := f.svc.ListTemplateLinkedChecks(f.ctx, f.org.Slug, f.tmpl.UID)
	r.NoError(err)
	r.NotContains(statesOf(list), f.own.UID)

	_, err = f.svc.DetachTemplateLink(f.ctx, f.org.Slug, f.own.UID)
	r.ErrorIs(err, checks.ErrNotTemplateLinked)
	_, err = f.svc.DetachTemplateLink(f.ctx, f.org.Slug, "missing")
	r.ErrorIs(err, checks.ErrCheckNotFound)
	_, err = f.svc.DetachTemplateLink(f.ctx, "missing-org", f.own.UID)
	r.ErrorIs(err, checks.ErrOrganizationNotFound)
}

func testSyncTypeKept(t *testing.T, f *syncFixture) {
	t.Helper()

	r := require.New(t)

	_, _, err := f.svc.UpsertCheck(f.ctx, f.org.Slug, *f.tmpl.Slug, &checks.UpsertCheckRequest{
		Name: "Template", Type: "http", Config: map[string]any{"url": "https://acme.com"},
	})
	r.ErrorIs(err, checks.ErrTemplateHasLinkedChecks)

	// The same type goes through.
	_, _, err = f.svc.UpsertCheck(f.ctx, f.org.Slug, *f.tmpl.Slug, &checks.UpsertCheckRequest{
		Name: "Template", Type: "js", Config: map[string]any{"script": syncScript},
		Labels: map[string]string{models.TemplateLabelKey: models.TemplateVisibilityPrivate, "team": "sso"},
	})
	r.NoError(err)

	// A deleted template leaves its linked checks orphan.
	r.NoError(f.db.DeleteCheck(t.Context(), f.tmpl.UID))

	read, err := f.svc.GetCheck(f.ctx, f.org.Slug, f.plain.UID, checks.GetCheckOptions{})
	r.NoError(err)
	r.Equal(checks.TemplateLinkStateOrphan, read.TemplateSource.State)
}

//nolint:tparallel // the subtests share one fixture and run in order
func TestTemplateSync_SQLite(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	runTemplateSyncSuite(t, dbSvc)
}

//nolint:tparallel // the subtests share one fixture and run in order
func TestTemplateSync_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()

	dbSvc, err := postgres.New(ctx, &postgres.Config{Embedded: true, Port: portTemplateSyncPG, RunMode: "test"})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = dbSvc.Close() })

	if initErr := dbSvc.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	runTemplateSyncSuite(t, dbSvc)
}

// TestTemplateSyncHTTP pins the wire contract of the sync routes.
func TestTemplateSyncHTTP(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	f := newSyncFixture(t, dbSvc)
	f.editTemplate(t)

	handler := checks.NewHandler(f.svc, &config.Config{})
	router := httpx.New()
	group := router.NewGroup("/api/v1/orgs/:org/checks")
	group.GET("/:checkUid/template/linked", handler.ListTemplateLinkedChecks)
	group.POST("/:checkUid/template/propagate", handler.PropagateTemplate)
	group.DELETE("/:checkUid/template-link", handler.DetachTemplateLink)
	group.PUT("/:slug", handler.UpsertCheck)

	do := func(reqCtx context.Context, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(reqCtx, method, "/api/v1/orgs/acme/checks"+path, strings.NewReader(body))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		return rec
	}

	rec := do(f.ctx, http.MethodGet, "/"+f.tmpl.UID+"/template/linked", "")
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), `"state":"behind"`)
	r.Contains(rec.Body.String(), `"hiddenCount":0`)

	rec = do(f.ctx, http.MethodGet, "/"+f.own.UID+"/template/linked", "")
	r.Equal(http.StatusNotFound, rec.Code, rec.Body.String())

	rec = do(f.ctx, http.MethodPost, "/"+f.tmpl.UID+"/template/propagate?dryRun=maybe", "")
	r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())

	rec = do(f.ctx, http.MethodPost, "/"+f.tmpl.UID+"/template/propagate", "{")
	r.Equal(http.StatusUnprocessableEntity, rec.Code, rec.Body.String())

	rec = do(teamaccess.WithScope(f.ctx, teamaccess.None()), http.MethodPost,
		"/"+f.tmpl.UID+"/template/propagate?dryRun=true", "")
	r.Equal(http.StatusForbidden, rec.Code, rec.Body.String())

	rec = do(f.ctx, http.MethodPost, "/"+f.tmpl.UID+"/template/propagate?dryRun=true", "")
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), `"action":"update"`)
	r.Contains(rec.Body.String(), `"dryRun":true`)

	rec = do(f.ctx, http.MethodPost, "/"+f.tmpl.UID+"/template/propagate", `{"checkUids": ["`+f.own.UID+`"]}`)
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())

	var result checks.TemplatePropagationResult
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &result))
	r.Equal(1, result.Updated)

	rec = do(f.ctx, http.MethodPut, "/"+*f.tmpl.Slug,
		`{"name": "T", "type": "http", "config": {"url": "https://acme.com"}}`)
	r.Equal(http.StatusConflict, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), string(base.ErrorCodeTemplateHasLinkedChecks))

	rec = do(f.ctx, http.MethodDelete, "/"+f.own.UID+"/template-link", "")
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), `"templateSource":{"kind":"source"`)

	rec = do(f.ctx, http.MethodDelete, "/"+f.own.UID+"/template-link", "")
	r.Equal(http.StatusConflict, rec.Code, rec.Body.String())
}
