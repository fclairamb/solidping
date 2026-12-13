package statuspages

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/statuspagecache"
)

// manifestContentType is the registered media type of a web app manifest.
const manifestContentType = "application/manifest+json"

// manifestThemeColor is the light page background of status0, the same value
// as web/status0/public/manifest.webmanifest and its index.html theme-color.
const manifestThemeColor = "#f5f9fc"

// manifestSizesAny is the "sizes"/"purpose" value of a scalable icon.
const manifestSizesAny = "any"

// ManifestIcon is one entry of a web app manifest's icons list.
type ManifestIcon struct {
	Src     string `json:"src"`
	Type    string `json:"type,omitempty"`
	Sizes   string `json:"sizes,omitempty"`
	Purpose string `json:"purpose,omitempty"`
}

// WebAppManifest is the per-page web app manifest (issue #1397).
//
// It deliberately has no start_url and no scope. Without start_url a browser
// uses the URL of the document that linked the manifest, which is the page the
// visitor was on when they chose "Add to Home Screen", whatever host and path
// served it (/s/<org>/<slug>, /s/<org>, or "/" on a custom domain). A
// start_url computed here would have to guess which of those it is.
//
//nolint:tagliatelle // W3C Web App Manifest wire format requires snake_case member names.
type WebAppManifest struct {
	Name            string         `json:"name"`
	ShortName       string         `json:"short_name"`
	Description     string         `json:"description,omitempty"`
	Display         string         `json:"display"`
	BackgroundColor string         `json:"background_color"`
	ThemeColor      string         `json:"theme_color"`
	Icons           []ManifestIcon `json:"icons"`
}

// BuildWebAppManifest builds the manifest of a resolved page: its own name,
// description and favicon, then the SolidPing icons as a fallback for
// platforms that want a large raster icon.
func BuildWebAppManifest(page *StatusPageResponse) WebAppManifest {
	manifest := WebAppManifest{
		Name:            page.Name,
		ShortName:       page.Name,
		Display:         "standalone",
		BackgroundColor: manifestThemeColor,
		ThemeColor:      manifestThemeColor,
	}

	if page.Description != nil {
		manifest.Description = strings.TrimSpace(*page.Description)
	}

	if page.FaviconURL != nil && *page.FaviconURL != "" {
		manifest.Icons = append(manifest.Icons, ManifestIcon{Src: *page.FaviconURL, Sizes: manifestSizesAny})
	}

	assets := config.StatusBasePath + "/assets/"
	manifest.Icons = append(manifest.Icons,
		ManifestIcon{Src: assets + "favicon.svg", Type: "image/svg+xml", Sizes: manifestSizesAny, Purpose: manifestSizesAny},
		ManifestIcon{Src: assets + "favicon-192.png", Type: "image/png", Sizes: "192x192"},
		ManifestIcon{Src: assets + "favicon-512.png", Type: "image/png", Sizes: "512x512"},
	)

	return manifest
}

// ViewStatusPageManifest serves the web app manifest of a status page. The
// status0 shell links it in place of the static one, so a page saved to a
// phone's home screen keeps its own name and reopens on itself.
//
// It goes through the same public lookup as ViewStatusPage, so a private,
// disabled or locked page 404s exactly like it does there. The shell only links
// it for a page it resolved; on a 404 the browser falls back to the document.
func (h *Handler) ViewStatusPageManifest(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	slug := httpx.Param(req, "slug")

	page, err := h.svc.ViewStatusPage(req.Context(), orgSlug, slug, ViewOptions{})
	if err != nil {
		return h.handlePublicError(writer, req, err)
	}

	body, err := json.Marshal(BuildWebAppManifest(&page))
	if err != nil {
		return h.WriteInternalError(writer, req, err)
	}

	writer.Header().Set("Content-Type", manifestContentType)
	statuspagecache.Apply(writer.Header(), page.Visibility, statuspagecache.PageMaxAgeFor(page.RefreshIntervalSeconds))
	writer.WriteHeader(http.StatusOK)
	_, _ = writer.Write(body)

	return nil
}

// ManifestPath is the request path of a page's manifest.
func ManifestPath(orgSlug, slug string) string {
	return "/api/v1/status-pages/" + url.PathEscape(orgSlug) + "/" + url.PathEscape(slug) +
		"/manifest.webmanifest"
}
