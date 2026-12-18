package checks_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

// Sharing check templates (spec 2026-12-17-32).

func newShareFixture(t *testing.T) *templateFixture {
	t.Helper()

	ctx := t.Context()
	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	return newTemplateFixture(t, dbSvc)
}

// sharedJSTemplate saves a JavaScript check as a private template, in org.
func (f *templateFixture) sharedJSTemplate(t *testing.T, slug string) checks.CheckResponse {
	t.Helper()

	r := require.New(t)
	source := f.createJS(t, slug+"-source")
	tmpl, err := f.svc.SaveAsTemplate(f.ctx, f.org.Slug, source.UID, &checks.SaveAsTemplateRequest{Slug: &slug})
	r.NoError(err)

	return tmpl
}

// declareAllowedHosts sets `allowedHosts: [env:BASE_URL]` on a stored check.
func (f *templateFixture) declareAllowedHosts(t *testing.T, uid string) {
	t.Helper()

	stored, err := f.db.GetCheck(f.ctx, f.org.UID, uid)
	require.NoError(t, err)

	config := stored.Config
	config["allowedHosts"] = []any{"env:BASE_URL"}
	require.NoError(t, f.db.UpdateCheck(f.ctx, uid, &models.CheckUpdate{Config: &config}))
}

func (f *templateFixture) hashOf(t *testing.T, tmpl checks.CheckResponse) string {
	t.Helper()

	stored, err := f.db.GetCheck(f.ctx, f.org.UID, tmpl.UID)
	require.NoError(t, err)

	resolved, err := f.svc.ResolveTemplate(f.ctx, f.org.Slug, &checks.ResolveTemplateRequest{
		Source: f.org.Slug + "/" + *stored.Slug,
	})
	require.NoError(t, err)

	return resolved.Template.Hash
}

type sharedDocument struct {
	Version      int    `json:"version"`
	Organization string `json:"organization"`
	Secrets      string `json:"secrets"`
	Checks       []struct {
		Slug    string            `json:"slug"`
		Type    string            `json:"type"`
		Config  map[string]any    `json:"config"`
		Labels  map[string]string `json:"labels"`
		Group   string            `json:"group"`
		Regions []string          `json:"regions"`
	} `json:"checks"`
	Defaults map[string]any              `json:"defaults"`
	Template checks.TemplateDocumentMeta `json:"template"`
}

func TestSharedTemplateRead(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newShareFixture(t)
	tmpl := f.sharedJSTemplate(t, "kc-login")

	_, err := f.svc.SharedTemplateDocument(f.ctx, f.org.Slug, "kc-login")
	r.ErrorIs(err, checks.ErrTemplateNotFound, "a private template is not readable")

	shared, err := f.svc.SetTemplateVisibility(f.ctx, f.org.Slug, tmpl.UID, models.TemplateVisibilityLink, false)
	r.NoError(err)
	r.Equal(models.TemplateVisibilityLink, shared.Template.Visibility)

	raw, err := f.svc.SharedTemplateDocument(f.ctx, f.org.Slug, "kc-login")
	r.NoError(err)
	r.NotContains(string(raw), "js-secret")
	r.NotContains(string(raw), `"labels"`)
	r.NotContains(string(raw), `"group"`)
	r.NotContains(string(raw), `"regions"`)
	r.NotContains(string(raw), f.org.UID)

	var doc sharedDocument
	r.NoError(json.Unmarshal(raw, &doc))
	r.Equal(2, doc.Version)
	r.Equal("stripped", doc.Secrets)
	r.Len(doc.Checks, 1)
	r.Equal("js", doc.Checks[0].Type)
	r.Equal(map[string]any{"PASSWORD": ""}, doc.Checks[0].Config["secrets"])
	r.Equal("acme/kc-login", doc.Template.Ref)
	r.Equal([]string{"config.secrets.PASSWORD"}, doc.Template.ExpectedSecrets)
	r.Equal(f.hashOf(t, tmpl), doc.Template.Hash)
	r.NotEmpty(doc.Template.UpdatedAt)

	// A normal check is never readable, whatever its labels.
	js := f.createJS(t, "kc-live")
	_, err = f.svc.SharedTemplateDocument(f.ctx, f.org.Slug, "kc-live")
	r.ErrorIs(err, checks.ErrTemplateNotFound)

	// A hand-written template label is refused upstream, so the check stays
	// unreadable.
	_, err = f.svc.CreateCheck(f.ctx, f.org.Slug, checks.CreateCheckRequest{
		Name: "Fake", Slug: "kc-fake", Type: "http", Config: map[string]any{"url": "https://www.acme.com"},
		Labels: map[string]string{models.TemplateLabelKey: models.TemplateVisibilityLink},
	})
	r.ErrorIs(err, checks.ErrReservedTemplateLabel)

	_, err = f.svc.SharedTemplateDocument(f.ctx, f.org.Slug, "kc-fake")
	r.ErrorIs(err, checks.ErrTemplateNotFound)

	_, err = f.svc.SharedTemplateDocument(f.ctx, "nope", "kc-login")
	r.ErrorIs(err, checks.ErrTemplateNotFound)

	// Not a template, an invalid visibility, a demo session.
	_, err = f.svc.SetTemplateVisibility(f.ctx, f.org.Slug, js.UID, models.TemplateVisibilityLink, true)
	r.ErrorIs(err, checks.ErrNotATemplate)

	_, err = f.svc.SetTemplateVisibility(f.ctx, f.org.Slug, tmpl.UID, "public", true)
	r.ErrorIs(err, checks.ErrTemplateVisibilityInvalid)

	_, err = f.svc.SetTemplateVisibility(f.ctx, f.org.Slug, "missing", models.TemplateVisibilityLink, true)
	r.ErrorIs(err, checks.ErrCheckNotFound)

	_, err = f.svc.SetTemplateVisibility(f.ctx, "nope", tmpl.UID, models.TemplateVisibilityLink, true)
	r.ErrorIs(err, checks.ErrOrganizationNotFound)

	demoCtx := context.WithValue(f.ctx, base.ContextKeyClaims, &auth.Claims{UserUID: f.user.UID, Demo: true})
	_, err = f.svc.SetTemplateVisibility(demoCtx, f.org.Slug, tmpl.UID, models.TemplateVisibilityLink, true)
	r.ErrorIs(err, checks.ErrDemoReadOnly)
}

func TestTemplateVisibilityRules(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newShareFixture(t)
	tmpl := f.sharedJSTemplate(t, "kc-vis")

	// listed is for a super admin.
	_, err := f.svc.SetTemplateVisibility(f.ctx, f.org.Slug, tmpl.UID, models.TemplateVisibilityListed, false)
	r.ErrorIs(err, checks.ErrTemplateListedNeedsSuperAdmin)

	// A js template expecting secrets is only listed with allowedHosts (spec
	// 2026-12-17-33); link does not require it.
	_, err = f.svc.SetTemplateVisibility(f.ctx, f.org.Slug, tmpl.UID, models.TemplateVisibilityListed, true)
	r.ErrorIs(err, checks.ErrTemplateListedNeedsAllowedHosts)

	f.declareAllowedHosts(t, tmpl.UID)

	_, err = f.svc.SetTemplateVisibility(f.ctx, f.org.Slug, tmpl.UID, models.TemplateVisibilityListed, true)
	r.NoError(err)

	list, err := f.svc.ListSharedTemplates(f.ctx, checks.SharedTemplateListOptions{})
	r.NoError(err)
	r.Len(list, 1)
	r.Equal("acme/kc-vis", list[0].Ref)
	r.Equal("js", list[0].Type)
	r.Equal(f.hashOf(t, tmpl), list[0].Hash)

	for _, opts := range []checks.SharedTemplateListOptions{
		{Type: "http"}, {Query: "nothing-like-it"},
	} {
		list, err = f.svc.ListSharedTemplates(f.ctx, opts)
		r.NoError(err)
		r.Empty(list)
	}

	list, err = f.svc.ListSharedTemplates(f.ctx, checks.SharedTemplateListOptions{Query: "KEYCLOAK", Limit: 1})
	r.NoError(err)
	r.Len(list, 1)

	// Each change is audited with the old and the new value; an unchanged
	// value writes nothing.
	_, err = f.svc.SetTemplateVisibility(f.ctx, f.org.Slug, tmpl.UID, models.TemplateVisibilityListed, true)
	r.NoError(err)

	events, err := f.db.ListEvents(f.ctx, &models.ListEventsFilter{
		OrganizationUID: f.org.UID, CheckUID: &tmpl.UID,
		EventTypes: []models.EventType{models.EventTypeCheckTemplateVisibilityChanged},
	})
	r.NoError(err)
	r.Len(events, 1)
	r.Equal("private", events[0].Payload["from"])
	r.Equal("listed", events[0].Payload["to"])
	r.NotNil(events[0].ActorUID)

	// The operator switch off: nothing is readable, nothing can be shared,
	// going back to private still works.
	f.svc.SetTemplateSharing(false)
	t.Cleanup(func() { f.svc.SetTemplateSharing(true) })

	_, err = f.svc.SharedTemplateDocument(f.ctx, f.org.Slug, "kc-vis")
	r.ErrorIs(err, checks.ErrTemplateNotFound)

	_, err = f.svc.ListSharedTemplates(f.ctx, checks.SharedTemplateListOptions{})
	r.ErrorIs(err, checks.ErrTemplateNotFound)

	_, err = f.svc.SetTemplateVisibility(f.ctx, f.org.Slug, tmpl.UID, models.TemplateVisibilityLink, true)
	r.ErrorIs(err, checks.ErrTemplateSharingDisabled)

	_, err = f.svc.SetTemplateVisibility(f.ctx, f.org.Slug, tmpl.UID, models.TemplateVisibilityPrivate, false)
	r.NoError(err)
}

// ipv6TLSServer serves handler over TLS on the IPv6 loopback, which the
// test's egress guard treats as public (egress.WithPublicOverride).
func ipv6TLSServer(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "[::1]:0")
	if err != nil {
		t.Skipf("no IPv6 loopback: %v", err)
	}

	server := httptest.NewUnstartedServer(handler)
	_ = server.Listener.Close()
	server.Listener = listener
	server.StartTLS()
	t.Cleanup(server.Close)

	return server
}

// guardedFetch makes the fixture fetch under an enforcing egress policy that
// treats ::1 as public and trusts the test servers' certificate.
func (f *templateFixture) guardedFetch(server *httptest.Server) {
	guard := egress.New(false, egress.WithPublicOverride(net.IPv6loopback))
	f.svc.SetEgressGuard(func() *egress.Guard { return guard })

	transport, _ := server.Client().Transport.(*http.Transport)
	f.svc.SetTemplateFetchTLSConfigForTest(transport.TLSClientConfig)
}

func serveBytes(body []byte) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write(body)
	})
}

// TestTemplateRoundTripThroughAFile is the path that needs no public
// instance: the document of a private template, downloaded, served from
// anywhere over https, resolves to the template's own hash.
func TestTemplateRoundTripThroughAFile(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newShareFixture(t)
	tmpl := f.sharedJSTemplate(t, "kc-file")

	document, slug, err := f.svc.TemplateDocument(f.ctx, f.org.Slug, tmpl.UID)
	r.NoError(err)
	r.Equal("kc-file", slug)

	server := ipv6TLSServer(t, serveBytes(document))
	f.guardedFetch(server)

	fileURL := server.URL + "/kc-file.template.json"
	resolved, err := f.svc.ResolveTemplate(f.ctx, f.org.Slug, &checks.ResolveTemplateRequest{Source: fileURL})
	r.NoError(err)
	r.Equal(f.hashOf(t, tmpl), resolved.Template.Hash)
	r.Equal(fileURL, resolved.Template.Ref)
	r.Equal([]string{"config.secrets.PASSWORD"}, resolved.Template.ExpectedSecrets)

	created, err := f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{
		CreateCheckRequest: checks.CreateCheckRequest{
			Slug: "kc-from-file", Config: map[string]any{"secrets": map[string]any{"PASSWORD": "mine"}},
		},
		Template: fileURL, Document: resolved.Document, Hash: resolved.Template.Hash,
	})
	r.NoError(err)
	r.Equal(fileURL, created.Labels[models.TemplateSourceLabelKey])
	r.Equal(resolved.Template.Hash, created.Labels[models.TemplateHashLabelKey])
	r.Equal(checks.TemplateSourceKindSource, created.TemplateSource.Kind)
	r.Equal("Keycloak login (template)", *created.Name)

	// Not a template: the download of a live check.
	_, _, err = f.svc.TemplateDocument(f.ctx, f.org.Slug, f.createJS(t, "kc-file-live").UID)
	r.ErrorIs(err, checks.ErrNotATemplate)
}

func TestResolveTemplateFromURL(t *testing.T) {
	t.Parallel()

	f := newShareFixture(t)
	tmpl := f.sharedJSTemplate(t, "kc-url")
	document, _, err := f.svc.TemplateDocument(f.ctx, f.org.Slug, tmpl.UID)
	require.NoError(t, err)

	var generic map[string]any
	require.NoError(t, json.Unmarshal(document, &generic))

	twoChecks := cloneJSON(t, generic)
	entries, _ := twoChecks["checks"].([]any)
	twoChecks["checks"] = append(entries, entries[0])

	unknownField := cloneJSON(t, generic)
	unknownField["surprise"] = true

	private := httptest.NewTLSServer(serveBytes(document))
	t.Cleanup(private.Close)

	mux := http.NewServeMux()
	mux.Handle("/one", serveBytes(document))
	mux.Handle("/two", serveBytes([]byte(mustJSON(t, twoChecks))))
	mux.Handle("/unknown", serveBytes([]byte(mustJSON(t, unknownField))))
	mux.Handle("/big", serveBytes([]byte(`{"pad": "`+strings.Repeat("x", 300<<10)+`"}`)))
	mux.Handle("/yaml", serveBytes([]byte("version: 2\nchecks:\n  - slug: y\n    type: http\n"+
		"    period: 1m\n    config:\n      url: https://www.acme.com\n")))
	mux.Handle("/missing", http.NotFoundHandler())
	mux.HandleFunc("/to-private", func(writer http.ResponseWriter, req *http.Request) {
		http.Redirect(writer, req, private.URL+"/doc", http.StatusFound)
	})
	mux.HandleFunc("/to-http", func(writer http.ResponseWriter, req *http.Request) {
		http.Redirect(writer, req, "http://[::1]/doc", http.StatusFound)
	})
	mux.HandleFunc("/loop", func(writer http.ResponseWriter, req *http.Request) {
		http.Redirect(writer, req, "/loop", http.StatusFound)
	})

	server := ipv6TLSServer(t, mux)
	f.guardedFetch(server)

	resolve := func(source string) (*checks.ResolvedTemplate, error) {
		return f.svc.ResolveTemplate(f.ctx, f.org.Slug, &checks.ResolveTemplateRequest{Source: source})
	}

	cases := []struct {
		name, source string
		want         error
		message      string
	}{
		{"two checks", server.URL + "/two", checks.ErrTemplateDocumentInvalid, "it holds 2 checks"},
		{"unknown field", server.URL + "/unknown", checks.ErrTemplateDocumentInvalid, "surprise"},
		{"redirect to a private address", server.URL + "/to-private", checks.ErrTemplateFetchDenied, ""},
		{"a private address", private.URL + "/doc", checks.ErrTemplateFetchDenied, ""},
		{"redirect to http", server.URL + "/to-http", checks.ErrTemplateURLInvalid, ""},
		{"too many redirects", server.URL + "/loop", checks.ErrTemplateFetchUnreachable, "redirects"},
		{"oversized body", server.URL + "/big", checks.ErrTemplateFetchTooLarge, ""},
		{"not found", server.URL + "/missing", checks.ErrTemplateFetchUnreachable, "HTTP 404"},
		{"plain http", "http://[::1]:1/doc", checks.ErrTemplateURLInvalid, ""},
		{"credentials", "https://u:p@[::1]/doc", checks.ErrTemplateURLInvalid, ""},
		{"too long", "https://acme.com/" + strings.Repeat("a", 2000), checks.ErrTemplateURLInvalid, ""},
		{"no such host", "https://nowhere.invalid/doc", checks.ErrTemplateFetchUnreachable, ""},
		{"closed port", "https://[::1]:1/doc", checks.ErrTemplateFetchUnreachable, ""},
	}

	for _, tc := range cases {
		_, resolveErr := resolve(tc.source)
		require.ErrorIs(t, resolveErr, tc.want, tc.name)
		require.Contains(t, resolveErr.Error(), tc.message, tc.name)
	}

	resolved, err := resolve(server.URL + "/one")
	require.NoError(t, err, "one check is accepted")
	require.Equal(t, f.hashOf(t, tmpl), resolved.Template.Hash)

	resolved, err = resolve(server.URL + "/yaml")
	require.NoError(t, err, "a YAML document is accepted")
	require.Contains(t, string(resolved.Document), `"url": "https://www.acme.com"`)
}

func cloneJSON(t *testing.T, in map[string]any) map[string]any {
	t.Helper()

	var out map[string]any
	require.NoError(t, json.Unmarshal([]byte(mustJSON(t, in)), &out))

	return out
}

func TestCreateFromTemplateDocument(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newShareFixture(t)
	tmpl := f.sharedJSTemplate(t, "kc-doc")
	document, _, err := f.svc.TemplateDocument(f.ctx, f.org.Slug, tmpl.UID)
	r.NoError(err)

	// Pasted, as text: ref is empty.
	pasted, err := json.Marshal(string(document))
	r.NoError(err)

	resolved, err := f.svc.ResolveTemplate(f.ctx, f.org.Slug, &checks.ResolveTemplateRequest{Document: pasted})
	r.NoError(err)
	r.Empty(resolved.Template.Ref)
	r.Equal(f.hashOf(t, tmpl), resolved.Template.Hash)

	create := func(slug, template string, hash string, linked *bool) (checks.CheckResponse, error) {
		return f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{
			CreateCheckRequest: checks.CreateCheckRequest{
				Name: "From doc", Slug: slug, Config: map[string]any{"secrets": map[string]any{"PASSWORD": "p"}},
			},
			Template: template, Document: resolved.Document, Hash: hash, Linked: linked,
		})
	}

	_, err = create("kc-doc-bad", "https://solidping.io/x.json", "0000", nil)
	r.ErrorIs(err, checks.ErrTemplateHashMismatch)

	linked := true
	_, err = create("kc-doc-linked", "https://solidping.io/x.json", resolved.Template.Hash, &linked)
	r.ErrorIs(err, checks.ErrTemplateLinkNotAllowed)

	_, err = f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{
		Template: "https://solidping.io/x.json",
	})
	r.ErrorIs(err, checks.ErrTemplateDocumentRequired)

	_, err = f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{
		CreateCheckRequest: checks.CreateCheckRequest{Type: "http"},
		Document:           resolved.Document, Hash: resolved.Template.Hash,
	})
	r.ErrorIs(err, checks.ErrInvalidCheckType)

	longURL := "https://files.acme.com/" + strings.Repeat("t", 200) + ".json"
	sources := map[string]string{
		"https://solidping.io/api/v1/orgs/acme/check-templates/keycloak-login": "solidping.io/acme/keycloak-login",
		"https://files.acme.com/kc.template.json":                              "https://files.acme.com/kc.template.json",
		longURL: "https://files.acme.com",
		"":      checks.TemplateSourceDocument,
	}

	index := 0
	for template, want := range sources {
		index++

		created, createErr := create("kc-doc-"+string(rune('a'+index)), template, resolved.Template.Hash, nil)
		r.NoError(createErr, template)
		r.Equal(want, created.Labels[models.TemplateSourceLabelKey], template)
		r.Equal(resolved.Template.Hash, created.Labels[models.TemplateHashLabelKey])
	}

	// A broken document, pasted.
	_, err = f.svc.ResolveTemplate(f.ctx, f.org.Slug, &checks.ResolveTemplateRequest{
		Document: json.RawMessage(`{"version": 3, "checks": []}`),
	})
	r.ErrorIs(err, checks.ErrTemplateDocumentInvalid)

	_, err = f.svc.ResolveTemplate(f.ctx, f.org.Slug, &checks.ResolveTemplateRequest{})
	r.ErrorIs(err, checks.ErrTemplateSourceRequired)
}

// TestCreateFromSharedTemplate: a template of this instance shared by link
// can be added by someone outside its organization, as a copy only.
func TestCreateFromSharedTemplate(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newShareFixture(t)

	// A template in an organization the caller does not belong to.
	other, err := f.svc.CreateCheck(f.ctx, f.other.Slug, checks.CreateCheckRequest{
		Name: "Other home", Slug: "other-home", Type: "http", Config: map[string]any{"url": "https://other.acme.com"},
	})
	r.NoError(err)

	slug := "other-home-template"
	tmpl, err := f.svc.SaveAsTemplate(f.ctx, f.other.Slug, other.UID, &checks.SaveAsTemplateRequest{Slug: &slug})
	r.NoError(err)

	request := func(linked *bool) *checks.CreateFromTemplateRequest {
		return &checks.CreateFromTemplateRequest{
			CreateCheckRequest: checks.CreateCheckRequest{Name: "Mine", Slug: "mine-" + slug},
			Template:           f.other.Slug + "/" + slug, Linked: linked,
		}
	}

	_, err = f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, request(nil))
	r.ErrorIs(err, checks.ErrTemplateNotFound, "a private template of another organization")

	_, err = f.svc.SetTemplateVisibility(f.ctx, f.other.Slug, tmpl.UID, models.TemplateVisibilityLink, false)
	r.NoError(err)

	linked := true
	_, err = f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, request(&linked))
	r.ErrorIs(err, checks.ErrTemplateLinkNotAllowed)

	created, err := f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, request(nil))
	r.NoError(err)
	r.Equal(checks.TemplateSourceKindSource, created.TemplateSource.Kind)
	r.Equal(f.other.Slug+"/"+slug, created.TemplateSource.Ref)

	resolved, err := f.svc.ResolveTemplate(f.ctx, f.org.Slug,
		&checks.ResolveTemplateRequest{Source: f.other.Slug + "/" + slug})
	r.NoError(err)
	r.Equal(created.TemplateSource.Hash, resolved.Template.Hash)
}

// TestTemplateShareHTTP pins the wire contract of the sharing routes.
func TestTemplateShareHTTP(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newShareFixture(t)
	tmpl := f.sharedJSTemplate(t, "kc-http")
	live := f.createJS(t, "kc-http-live")

	handler := checks.NewHandler(f.svc, &config.Config{})
	router := httpx.New()
	group := router.NewGroup("/api/v1/orgs/:org")
	group.PUT("/checks/:checkUid/template/visibility", handler.SetTemplateVisibility)
	group.GET("/checks/:checkUid/template/document", handler.DownloadTemplateDocument)
	group.POST("/checks/from-template", handler.CreateCheckFromTemplate)
	group.GET("/check-templates/:slug", handler.GetSharedTemplate)
	group.POST("/check-templates/resolve", handler.ResolveTemplate)
	router.NewGroup("/api/v1").GET("/check-templates", handler.ListSharedTemplates)

	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(f.ctx, method, "/api/v1"+path, strings.NewReader(body))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		return rec
	}

	visibility := "/orgs/acme/checks/" + tmpl.UID + "/template/visibility"

	rec := do(http.MethodPut, visibility, `{`)
	r.Equal(http.StatusUnprocessableEntity, rec.Code, rec.Body.String())

	rec = do(http.MethodPut, visibility, `{"visibility": "public"}`)
	r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), `"visibility"`)

	rec = do(http.MethodPut, "/orgs/acme/checks/"+live.UID+"/template/visibility", `{"visibility": "link"}`)
	r.Equal(http.StatusConflict, rec.Code, rec.Body.String())

	rec = do(http.MethodPut, visibility, `{"visibility": "listed"}`)
	r.Equal(http.StatusForbidden, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), string(base.ErrorCodeForbidden))

	// As a super admin: refused while the template declares no allowedHosts.
	rec = httptest.NewRecorder()
	superAdmin := context.WithValue(f.ctx, base.ContextKeyUser, &models.User{SuperAdmin: true})
	router.ServeHTTP(rec, httptest.NewRequestWithContext(superAdmin, http.MethodPut,
		"/api/v1"+visibility, strings.NewReader(`{"visibility": "listed"}`)))
	r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), string(base.ErrorCodeValidationError))
	r.Contains(rec.Body.String(), "allowedHosts")

	rec = do(http.MethodGet, "/orgs/acme/check-templates/kc-http", "")
	r.Equal(http.StatusNotFound, rec.Code, rec.Body.String())

	rec = do(http.MethodPut, visibility, `{"visibility": "link"}`)
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())

	rec = do(http.MethodGet, "/orgs/acme/check-templates/kc-http", "")
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())
	r.Equal("public, max-age=60", rec.Header().Get("Cache-Control"))
	r.Equal("application/json", rec.Header().Get("Content-Type"))

	rec = do(http.MethodGet, "/check-templates?limit=0", "")
	r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())

	rec = do(http.MethodGet, "/check-templates?limit=5&q=kc&type=js", "")
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())
	r.JSONEq(`{"data": []}`, rec.Body.String())

	rec = do(http.MethodGet, "/orgs/acme/checks/"+tmpl.UID+"/template/document", "")
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())
	r.Equal(`attachment; filename="kc-http.template.json"`, rec.Header().Get("Content-Disposition"))
	document := rec.Body.String()

	rec = do(http.MethodGet, "/orgs/acme/checks/"+live.UID+"/template/document", "")
	r.Equal(http.StatusConflict, rec.Code, rec.Body.String())

	rec = do(http.MethodPost, "/orgs/acme/check-templates/resolve", `{`)
	r.Equal(http.StatusUnprocessableEntity, rec.Code, rec.Body.String())

	rec = do(http.MethodPost, "/orgs/acme/check-templates/resolve", `{}`)
	r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), `"source"`)

	rec = do(http.MethodPost, "/orgs/acme/check-templates/resolve", `{"source": "http://acme.com/t.json"}`)
	r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), `"source"`)

	rec = do(http.MethodPost, "/orgs/acme/check-templates/resolve", `{"document": {"version": 2, "checks": []}}`)
	r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), "it holds 0 checks")

	rec = do(http.MethodPost, "/orgs/acme/check-templates/resolve", `{"document": `+document+`}`)
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())

	var resolved checks.ResolvedTemplate
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &resolved))

	rec = do(http.MethodPost, "/orgs/acme/checks/from-template",
		`{"template": "https://acme.com/t.json", "document": `+document+`, "hash": "nope"}`)
	r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), `"hash"`)

	rec = do(http.MethodPost, "/orgs/acme/checks/from-template", `{"template": "https://acme.com/t.json"}`)
	r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), `"document"`)

	rec = do(http.MethodPost, "/orgs/acme/checks/from-template", `{"slug": "kc-http-doc", "document": `+document+
		`, "hash": "`+resolved.Template.Hash+`", "config": {"secrets": {"PASSWORD": "p"}}}`)
	r.Equal(http.StatusCreated, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), `"templateSource":{"kind":"source","ref":"document"`)

	// Sharing off.
	f.svc.SetTemplateSharing(false)

	rec = do(http.MethodPut, visibility, `{"visibility": "link"}`)
	r.Equal(http.StatusForbidden, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), string(base.ErrorCodeTemplateSharingDisabled))

	rec = do(http.MethodGet, "/orgs/acme/check-templates/kc-http", "")
	r.Equal(http.StatusNotFound, rec.Code, rec.Body.String())

	rec = do(http.MethodGet, "/check-templates", "")
	r.Equal(http.StatusNotFound, rec.Code, rec.Body.String())
}

func TestTemplateShareNotFoundPaths(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newShareFixture(t)
	tmpl := f.sharedJSTemplate(t, "kc-paths")

	_, _, err := f.svc.TemplateDocument(f.ctx, "nope", tmpl.UID)
	r.ErrorIs(err, checks.ErrOrganizationNotFound)

	_, _, err = f.svc.TemplateDocument(f.ctx, f.org.Slug, "missing")
	r.ErrorIs(err, checks.ErrCheckNotFound)

	_, err = f.svc.SharedTemplateDocument(f.ctx, f.org.Slug, "missing")
	r.ErrorIs(err, checks.ErrTemplateNotFound)

	_, err = f.svc.ResolveTemplate(f.ctx, "nope", &checks.ResolveTemplateRequest{Source: "acme/kc-paths"})
	r.ErrorIs(err, checks.ErrOrganizationNotFound)

	_, err = f.svc.ResolveTemplate(f.ctx, f.org.Slug, &checks.ResolveTemplateRequest{Source: "bad"})
	r.ErrorIs(err, checks.ErrTemplateRefInvalid)

	_, err = f.svc.ResolveTemplate(f.ctx, f.org.Slug, &checks.ResolveTemplateRequest{Source: "acme/missing"})
	r.ErrorIs(err, checks.ErrTemplateNotFound)

	_, err = f.svc.ResolveTemplate(f.ctx, f.org.Slug, &checks.ResolveTemplateRequest{Source: "acme-other/missing"})
	r.ErrorIs(err, checks.ErrTemplateNotFound)

	_, err = f.svc.ResolveTemplate(f.ctx, f.org.Slug, &checks.ResolveTemplateRequest{Source: "nope/missing"})
	r.ErrorIs(err, checks.ErrTemplateNotFound)

	// A document with a reserved label in the caller's labels.
	document, _, err := f.svc.TemplateDocument(f.ctx, f.org.Slug, tmpl.UID)
	r.NoError(err)

	_, err = f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{
		CreateCheckRequest: checks.CreateCheckRequest{Labels: map[string]string{models.TemplateHashLabelKey: "x"}},
		Document:           document, Hash: "x",
	})
	r.ErrorIs(err, checks.ErrReservedTemplateLabel)

	_, err = f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{
		Document: json.RawMessage(`{"version": 2, "checks": []}`), Hash: "x",
	})
	r.ErrorIs(err, checks.ErrTemplateDocumentInvalid)
}
