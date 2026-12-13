package statuspages

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/statuspagelock"
)

// newManifestRequest builds GET /status-pages/{org}/{slug}/manifest.webmanifest
// with the chi route params the real router sets.
func newManifestRequest(orgSlug, slug string) (*http.Request, *httptest.ResponseRecorder) {
	req := httptest.NewRequestWithContext(
		context.Background(), http.MethodGet, ManifestPath(orgSlug, slug), nil)

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("org", orgSlug)
	rctx.URLParams.Add("slug", slug)
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	return req, httptest.NewRecorder()
}

// TestViewStatusPageManifest pins issue #1397: the manifest carries the page's
// own name and no start_url, so a page added to an iPhone home screen reopens
// on itself instead of a fixed URL.
func TestViewStatusPageManifest(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, _, svc, _ := passwordSetup(t)

	description := "  Our API  "
	_, err := svc.CreateStatusPage(ctx, "acme", &CreateStatusPageRequest{
		Name: "Acme API", Slug: "api", Description: &description,
	})
	r.NoError(err)

	h := NewHandler(svc, &config.Config{})
	req, rec := newManifestRequest("acme", "api")
	req = statuspagelock.WithRequestGrant(req)

	r.NoError(h.ViewStatusPageManifest(rec, req))
	r.Equal(http.StatusOK, rec.Code)
	r.Equal("application/manifest+json", rec.Header().Get("Content-Type"))

	var manifest map[string]any
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &manifest))
	r.Equal("Acme API", manifest["name"])
	r.Equal("Acme API", manifest["short_name"])
	r.Equal("Our API", manifest["description"])
	r.Equal("standalone", manifest["display"])
	r.NotContains(manifest, "start_url")
	r.NotContains(manifest, "scope")

	icons, ok := manifest["icons"].([]any)
	r.True(ok)
	r.Len(icons, 3)
	first, ok := icons[0].(map[string]any)
	r.True(ok)
	r.Equal("/s/assets/favicon.svg", first["src"])
}

// TestViewStatusPageManifestHiddenPages: an unknown or private page 404s like
// the page view, so the manifest cannot be used to probe page names.
func TestViewStatusPageManifestHiddenPages(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, _, svc, _ := passwordSetup(t)

	private := "private"
	_, err := svc.CreateStatusPage(ctx, "acme", &CreateStatusPageRequest{
		Name: "Acme Hidden", Slug: "hidden", Visibility: &private,
	})
	r.NoError(err)

	h := NewHandler(svc, &config.Config{})

	for _, slug := range []string{"ghost", "hidden"} {
		req, rec := newManifestRequest("acme", slug)
		req = statuspagelock.WithRequestGrant(req)

		r.NoError(h.ViewStatusPageManifest(rec, req))
		r.Equal(http.StatusNotFound, rec.Code, slug)
		r.NotContains(rec.Body.String(), "Acme Hidden", slug)
	}
}

func TestBuildWebAppManifestPutsFaviconFirst(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	favicon := "/pub/status-page-assets/abc/favicon"

	manifest := BuildWebAppManifest(&StatusPageResponse{Name: "Acme", FaviconURL: &favicon})
	r.Len(manifest.Icons, 4)
	r.Equal(favicon, manifest.Icons[0].Src)
}

func TestManifestPathEscapesSegments(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	r.Equal("/api/v1/status-pages/acme/a%2Fb/manifest.webmanifest", ManifestPath("acme", "a/b"))
}
