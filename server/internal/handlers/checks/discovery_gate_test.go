package checks_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

// The discovery gate fails closed on every caller-driven path (spec
// 2026-12-20-01): from-template, version restore and approve, template
// propagate and clone.

// gateFixture is an organization with an admin (alice) and a `user` member
// (bob), and the check routes these paths take.
type gateFixture struct {
	*templateFixture

	bob    *models.User
	router *httpx.Router
}

func newGateFixture(t *testing.T) *gateFixture {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	f := &gateFixture{templateFixture: newTemplateFixture(t, dbSvc)}

	f.bob = models.NewUser("bob@acme.com")
	r.NoError(dbSvc.CreateUser(ctx, f.bob))
	r.NoError(dbSvc.CreateOrganizationMember(ctx,
		models.NewOrganizationMember(f.org.UID, f.bob.UID, models.MemberRoleUser)))

	handler := checks.NewHandler(f.svc, &config.Config{})
	f.router = httpx.New()
	group := f.router.NewGroup("/api/v1/orgs/:org/checks")
	group.POST("/from-template", handler.CreateCheckFromTemplate)
	group.POST("/:checkUid/clone", handler.CloneCheck)
	group.POST("/:checkUid/template/propagate", handler.PropagateTemplate)
	group.POST("/:checkUid/versions/:version/restore", handler.RestoreCheckVersion)
	group.POST("/:checkUid/versions/:version/approve", handler.ApproveCheckVersion)

	return f
}

// as is the request context of a signed-in member, as the auth middleware
// leaves it.
func (f *gateFixture) as(t *testing.T, user *models.User) context.Context {
	t.Helper()

	ctx := context.WithValue(t.Context(), base.ContextKeyClaims, &auth.Claims{UserUID: user.UID})
	ctx = audit.WithUser(ctx, user.UID, models.ActorTypeUser)
	ctx = context.WithValue(ctx, base.ContextKeyUser, user)

	return context.WithValue(ctx, base.ContextKeyOrganization, f.org)
}

func (f *gateFixture) post(t *testing.T, user *models.User, path, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(
		f.as(t, user), http.MethodPost, "/api/v1/orgs/"+f.org.Slug+"/checks"+path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	return rec
}

// admin is a service context of alice, allowed to change discovery.
func (f *gateFixture) admin() context.Context {
	return checks.WithDiscoveryEditor(f.ctx, true)
}

// lanScan creates a lan-scan check as the admin.
func (f *gateFixture) lanScan(t *testing.T, slug string, discovery any) checks.CheckResponse {
	t.Helper()

	cfg := map[string]any{"cidrs": []any{"192.168.1.0/24"}}
	if discovery != nil {
		cfg[checkerdef.DiscoveryConfigKey] = discovery
	}

	created, err := f.svc.CreateCheck(f.admin(), f.org.Slug, checks.CreateCheckRequest{
		Name: slug, Slug: slug, Type: string(checkerdef.CheckTypeLANScan), Config: cfg,
	})
	require.NoError(t, err)

	return created
}

func (f *gateFixture) storedDiscovery(t *testing.T, checkUID string) checkerdef.DiscoverySettings {
	t.Helper()

	check, err := f.db.GetCheck(t.Context(), f.org.UID, checkUID)
	require.NoError(t, err)

	settings, err := checkerdef.DiscoverySettingsFrom(check.Config)
	require.NoError(t, err)

	return settings
}

func requireDiscoveryForbidden(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()

	require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), checks.ErrDiscoveryAdminOnly.Error())
}

func TestCanEditDiscovery(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	r.False(checks.CanEditDiscovery(ctx), "a context without a mark fails closed")
	r.True(checks.CanEditDiscovery(checks.WithDiscoverySystem(ctx)))
	r.True(checks.CanEditDiscovery(checks.WithDiscoveryEditor(ctx, true)))
	r.False(checks.CanEditDiscovery(checks.WithDiscoveryEditor(ctx, false)))
}

func TestDiscoveryGateFromTemplate(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newGateFixture(t)

	source := f.lanScan(t, "lan-source", nil)
	tmpl, err := f.svc.SaveAsTemplate(f.admin(), f.org.Slug, source.UID, &checks.SaveAsTemplateRequest{})
	r.NoError(err)

	ref := f.org.Slug + "/" + *tmpl.Slug
	body := func(slug string, discovery bool) string {
		cfg := `{"cidrs": ["10.0.0.0/24"]}`
		if discovery {
			cfg = `{"cidrs": ["10.0.0.0/24"], "discovery": {"enabled": true}}`
		}

		return `{"template": "` + ref + `", "name": "` + slug + `", "slug": "` + slug + `", "config": ` + cfg + `}`
	}

	requireDiscoveryForbidden(t, f.post(t, f.bob, "/from-template", body("by-bob", true)))

	rec := f.post(t, f.user, "/from-template", body("by-alice", true))
	r.Equal(http.StatusCreated, rec.Code, rec.Body.String())

	var created checks.CheckResponse
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &created))
	r.True(f.storedDiscovery(t, created.UID).Present)

	rec = f.post(t, f.bob, "/from-template", body("plain-by-bob", false))
	r.Equal(http.StatusCreated, rec.Code, rec.Body.String())
}

func TestDiscoveryGateRestoreVersion(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newGateFixture(t)

	check := f.lanScan(t, "lan-versions", nil) // v1

	on := map[string]any{"cidrs": []any{"192.168.1.0/24"}, "discovery": map[string]any{"enabled": true}}
	_, err := f.svc.UpdateCheck(f.admin(), f.org.Slug, check.UID, &checks.UpdateCheckRequest{Config: &on}) // v2
	r.NoError(err)

	off := map[string]any{"cidrs": []any{"192.168.1.0/24"}, "discovery": nil}
	renamed := "lan-versions renamed"
	_, err = f.svc.UpdateCheck(f.admin(), f.org.Slug, check.UID,
		&checks.UpdateCheckRequest{Config: &off, Name: &renamed}) // v3
	r.NoError(err)
	r.False(f.storedDiscovery(t, check.UID).Present)

	restore := func(version int) string {
		return "/" + check.UID + "/versions/" + strconv.Itoa(version) + "/restore"
	}

	requireDiscoveryForbidden(t, f.post(t, f.bob, restore(2), ""))
	r.False(f.storedDiscovery(t, check.UID).Present)

	// v1 has the discovery settings of the current check: restored.
	rec := f.post(t, f.bob, restore(1), "")
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), `"name":"lan-versions"`)

	rec = f.post(t, f.user, restore(2), "")
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())
	r.True(f.storedDiscovery(t, check.UID).Present)
}

func TestDiscoveryGateApproveVersion(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newGateFixture(t)

	check := f.lanScan(t, "lan-proposal", nil)

	latest, err := f.db.GetLatestAppliedCheckVersion(t.Context(), check.UID)
	r.NoError(err)

	snapshot := models.JSONMap{}
	for key, value := range latest.Snapshot {
		snapshot[key] = value
	}

	snapshot["config"] = map[string]any{"cidrs": []any{"192.168.1.0/24"}, "discovery": map[string]any{}}

	row := models.NewCheckVersion(latest.OrganizationUID, check.UID, snapshot, "")
	row.BaseVersion = &latest.Version
	row.Origin = models.CheckVersionOriginAIRepair
	r.NoError(f.db.CreateCheckVersionProposal(t.Context(), row))

	approve := "/" + check.UID + "/versions/" + strconv.Itoa(row.Version) + "/approve"

	requireDiscoveryForbidden(t, f.post(t, f.bob, approve, ""))
	r.False(f.storedDiscovery(t, check.UID).Present)

	rec := f.post(t, f.user, approve, "")
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())
	r.True(f.storedDiscovery(t, check.UID).Present)
}

func TestDiscoveryGatePropagateTemplate(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newGateFixture(t)

	source := f.lanScan(t, "lan-tmpl-source", nil)
	tmpl, err := f.svc.SaveAsTemplate(f.admin(), f.org.Slug, source.UID, &checks.SaveAsTemplateRequest{})
	r.NoError(err)

	linked, err := f.svc.CreateCheckFromTemplate(f.admin(), f.org.Slug, &checks.CreateFromTemplateRequest{
		Template:           f.org.Slug + "/" + *tmpl.Slug,
		CreateCheckRequest: checks.CreateCheckRequest{Name: "lan-linked", Slug: "lan-linked"},
	})
	r.NoError(err)
	r.False(f.storedDiscovery(t, linked.UID).Present)

	on := map[string]any{"cidrs": []any{"192.168.1.0/24"}, "discovery": map[string]any{"enabled": true}}
	_, err = f.svc.UpdateCheck(f.admin(), f.org.Slug, tmpl.UID, &checks.UpdateCheckRequest{Config: &on})
	r.NoError(err)

	propagate := "/" + tmpl.UID + "/template/propagate"

	// The plan is open to anyone who may propagate: it writes nothing.
	rec := f.post(t, f.bob, propagate+"?dryRun=true", "")
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())

	requireDiscoveryForbidden(t, f.post(t, f.bob, propagate, ""))
	r.False(f.storedDiscovery(t, linked.UID).Present)

	rec = f.post(t, f.user, propagate, "")
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())

	var result checks.TemplatePropagationResult
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &result))
	r.Equal(1, result.Updated, rec.Body.String())
	r.True(f.storedDiscovery(t, linked.UID).Present)
}

// A propagation that leaves the discovery settings as they are is not the
// gate's business, and one the caller selected elsewhere neither.
func TestDiscoveryGatePropagateUnchanged(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newGateFixture(t)

	source := f.lanScan(t, "lan-same-source", nil)
	tmpl, err := f.svc.SaveAsTemplate(f.admin(), f.org.Slug, source.UID, &checks.SaveAsTemplateRequest{})
	r.NoError(err)

	linked, err := f.svc.CreateCheckFromTemplate(f.admin(), f.org.Slug, &checks.CreateFromTemplateRequest{
		Template:           f.org.Slug + "/" + *tmpl.Slug,
		CreateCheckRequest: checks.CreateCheckRequest{Name: "lan-same", Slug: "lan-same"},
	})
	r.NoError(err)

	wider := map[string]any{"cidrs": []any{"192.168.2.0/24"}}
	_, err = f.svc.UpdateCheck(f.admin(), f.org.Slug, tmpl.UID, &checks.UpdateCheckRequest{Config: &wider})
	r.NoError(err)

	propagate := "/" + tmpl.UID + "/template/propagate"

	rec := f.post(t, f.bob, propagate, `{"checkUids": ["`+linked.UID+`"]}`)
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), `"updated":1`)
}

func TestDiscoveryGateClone(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newGateFixture(t)

	listing := f.lanScan(t, "lan-listing", map[string]any{"enabled": true})

	rec := f.post(t, f.bob, "/"+listing.UID+"/clone", `{"slug": "lan-bob-copy"}`)
	r.Equal(http.StatusCreated, rec.Code, rec.Body.String())

	var bobCopy checks.CheckResponse
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &bobCopy))
	r.False(f.storedDiscovery(t, bobCopy.UID).Present, "a copy made below admin does not list")
	r.True(f.storedDiscovery(t, listing.UID).Present, "the source keeps its settings")

	rec = f.post(t, f.user, "/"+listing.UID+"/clone", `{"slug": "lan-alice-copy"}`)
	r.Equal(http.StatusCreated, rec.Code, rec.Body.String())

	var aliceCopy checks.CheckResponse
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &aliceCopy))
	r.True(f.storedDiscovery(t, aliceCopy.UID).Present)
}
