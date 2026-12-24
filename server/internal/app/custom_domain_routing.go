package app

import (
	"context"
	"html"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/fclairamb/solidping/server/internal/agentregistry"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/files"
	"github.com/fclairamb/solidping/server/internal/handlers/statuspageassets"
	"github.com/fclairamb/solidping/server/internal/handlers/statuspages"
	"github.com/fclairamb/solidping/server/internal/i18n"
	"github.com/fclairamb/solidping/server/internal/statuspagecache"
	"github.com/fclairamb/solidping/server/internal/statuspagekiosk"
	"github.com/fclairamb/solidping/server/internal/statuspagelock"
)

// customDomainCacheTTL bounds how long a host->page resolution (positive OR
// negative) is cached. It keeps random-host scans off the DB while ensuring a
// de-verified/disabled page stops being served within the TTL.
const customDomainCacheTTL = 60 * time.Second

// Path prefixes used by the custom-host allowlist routing.
const (
	routeStatus = config.StatusBasePath
	routeDash   = config.DashboardBasePath

	// The prefixes the two SPAs used to be mounted at (spec 2026-09-09-01).
	// routeLegacyStatus0 gets a permanent redirect onto routeStatus on the
	// SAME host; routeLegacyDash0 stays in the deny-list forever, because a
	// customer's status domain must never redirect a visitor into the
	// SolidPing dashboard — not even via the legacy hop.
	routeLegacyStatus0 = config.LegacyStatusBasePath
	routeLegacyDash0   = config.LegacyDashboardBasePath

	routeDocs    = "/docs"
	routeMetrics = "/metrics"

	// The /demo shortcut into the shared public live demo (spec
	// 2026-09-08-02). Forbidden here for the same reason routeDash is: a
	// customer's status-page domain must never redirect a visitor into the
	// SolidPing dashboard.
	routeDemo = "/demo"

	// The embeddable live widget. It is served on a custom host for the same
	// reason it exists at all: the snippet a customer pastes into their own
	// site points at the hostname they know their status page by, which for
	// anyone using this feature IS the custom domain.
	routeEmbed = "/embed/"

	// Unauthenticated management endpoints the status0 SPA needs on a custom
	// host (the footer renders the build it is talking to).
	routeMgmtVersion = "/api/mgmt/version"
	routeMgmtHealth  = "/api/mgmt/health"

	// The agent image registry (spec 2026-11-22-04). Main host only: a
	// customer's status domain is not a SolidPing registry.
	routeAgentRegistry = agentregistry.PathPrefix
)

// resolvedCustomDomain is the cached resolution of a custom host to a servable
// status page (org slug + page slug for the SPA bootstrap, plus name/description
// for OG-meta injection).
type resolvedCustomDomain struct {
	// UID is the page's UID. It scopes /pub/status-page-assets/ on the custom
	// host to this page's own logo and favicon.
	UID         string
	OrgSlug     string
	Slug        string
	Name        string
	Description *string
	// Visibility is the page's stored visibility. A `password` page IS routed
	// here (the unlock form has to appear somewhere), and the shell served for
	// it embeds the page name and description as OG metadata — so the shell
	// inherits the same who-may-cache-this rule as the API behind it
	// (spec 2026-08-22-06).
	Visibility string
	// EmbedOrigins is the owning org's statuspage.allowed_embed_origins,
	// resolved with the page and cached with it (spec 2026-09-25-28), so the
	// shell's frame-ancestors costs no extra query per request.
	EmbedOrigins []string
}

// customDomainResolution is what a host resolves to. The three cases are
// deliberately distinct:
//
//   - page != nil                 servable: render the status page
//   - page == nil, known == true  a status page HOLDS this domain but is not
//     currently servable (demoted, disabled, private). This must NOT fall
//     through to the instance's own-host routing — that served the operator
//     dashboard on a customer's hostname. It gets a legible error page instead.
//   - page == nil, known == false not ours at all; fall through unchanged.
type customDomainResolution struct {
	page  *resolvedCustomDomain
	known bool
	// reason is a machine-ish token explaining why a known domain is not
	// servable, used to pick the wording of the error page.
	reason string
}

// Reasons a known custom domain is not currently servable.
const (
	// reasonUnverified means the domain's DNS verification is not (or no
	// longer) in place — the demoted state the re-verification sweep produces.
	reasonUnverified = "unverified"
	// reasonUnavailable means the page itself is disabled or not public.
	reasonUnavailable = "unavailable"
)

// customDomainCacheEntry holds a resolution and its expiry. A dedicated
// map+mutex cache is used instead of utils/cache.Cache[T] because that cache's
// weak.Pointer semantics make negative sentinels (and short-lived positive
// entries) unreliable — the spec's open-question escape hatch.
type customDomainCacheEntry struct {
	resolution customDomainResolution
	expiresAt  time.Time
}

// customDomainCache is a small TTL cache for host -> page resolutions. now is
// an injectable clock (defaulting to time.Now) so tests can pin or advance
// time instead of racing the real wall clock: a parent test seeds the cache
// and its parallel subtests only run once a `-parallel` slot frees up, which
// under a loaded `go test ./...` can be well past a short TTL (spec
// 2026-09-25-33).
type customDomainCache struct {
	mu      sync.RWMutex
	entries map[string]customDomainCacheEntry
	ttl     time.Duration
	now     func() time.Time
}

func newCustomDomainCache(ttl time.Duration) *customDomainCache {
	return &customDomainCache{
		entries: make(map[string]customDomainCacheEntry),
		ttl:     ttl,
		now:     time.Now,
	}
}

// get returns the cached resolution and whether the host was cached at all.
func (c *customDomainCache) get(host string) (customDomainResolution, bool) {
	c.mu.RLock()
	entry, ok := c.entries[host]
	c.mu.RUnlock()

	if !ok || c.now().After(entry.expiresAt) {
		return customDomainResolution{}, false
	}

	return entry.resolution, true
}

func (c *customDomainCache) set(host string, resolution customDomainResolution) {
	c.mu.Lock()
	c.entries[host] = customDomainCacheEntry{resolution: resolution, expiresAt: c.now().Add(c.ttl)}
	c.mu.Unlock()
}

// handlerWithCustomDomains wraps the main handler chain so a request whose Host
// is a verified custom domain is served the status page (rewrite, not redirect —
// the browser stays on the custom host). Reserved and unknown hosts fall through
// to next unchanged.
func (s *Server) handlerWithCustomDomains(next http.Handler) http.Handler {
	if s.customDomainCache == nil {
		return next
	}

	return http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		host := hostOnly(req.Host)
		if host == "" || s.isReservedCustomHost(host) {
			next.ServeHTTP(writer, req)

			return
		}

		resolved := s.resolveCustomDomain(req.Context(), host)

		switch {
		case resolved.page != nil:
			s.serveCustomHost(writer, req, resolved.page)
		case resolved.known:
			s.applyBaselineHeaders(writer)
			serveCustomDomainUnavailable(writer, req, host, resolved.reason)
		default:
			next.ServeHTTP(writer, req)
		}
	})
}

// hostOnly strips any port and one FQDN trailing dot, and lowercases a
// request Host. Without the dot strip, "status.acme.com." missed the stored
// (dot-less) custom domain and fell through to the instance's own routing,
// serving the dashboard under the customer's status hostname.
func hostOnly(reqHost string) string {
	host := reqHost
	if h, _, err := net.SplitHostPort(reqHost); err == nil {
		host = h
	}

	return strings.ToLower(strings.TrimSuffix(host, "."))
}

// isReservedCustomHost reports whether a host is one of the instance's own
// hostnames (base-url host, docs host, CNAME target), which must never be
// treated as a customer custom domain.
func (s *Server) isReservedCustomHost(host string) bool {
	for _, reserved := range s.reservedCustomHosts() {
		if host == reserved {
			return true
		}
	}

	return false
}

// reservedCustomHosts returns the instance's own hostnames.
func (s *Server) reservedCustomHosts() []string {
	hosts := make([]string, 0, 3)

	if target := s.config.CustomDomainCNAMETarget(); target != "" {
		hosts = append(hosts, target)
	}

	if docs := strings.ToLower(strings.TrimSpace(s.config.Server.DocsHost)); docs != "" {
		hosts = append(hosts, docs)
	}

	if parsed, err := url.Parse(s.config.Server.BaseURL); err == nil {
		if base := strings.ToLower(parsed.Hostname()); base != "" {
			hosts = append(hosts, base)
		}
	}

	return hosts
}

// resolveCustomDomain resolves a host, using the TTL cache. Both the servable
// and the known-but-unservable answers are cached, so a demoted domain under
// load costs one lookup per TTL rather than one per request.
func (s *Server) resolveCustomDomain(ctx context.Context, host string) customDomainResolution {
	if cached, ok := s.customDomainCache.get(host); ok {
		return cached
	}

	resolved := s.lookupCustomDomain(ctx, host)
	s.customDomainCache.set(host, resolved)

	return resolved
}

// lookupCustomDomain hits the DB and enforces the verified+enabled+public gate,
// distinguishing "not ours" from "ours but not currently servable".
func (s *Server) lookupCustomDomain(ctx context.Context, host string) customDomainResolution {
	if s.dbService == nil {
		// A production Server is always wired with a non-nil dbService — this
		// guard exists for tests that build a Server around a pre-seeded
		// customDomainCache and never expect a real DB call. Reaching here means
		// the cache missed for this host (an unseeded host, a TTL expiry, or a
		// scheduling-dependent miss under t.Parallel()). Log loudly and answer
		// "not ours" rather than dereferencing the nil dbService below, which
		// would panic the whole test binary instead of failing just this case.
		slog.ErrorContext(ctx, "customDomainRouting: cache miss for host with nil dbService", "host", host)

		return customDomainResolution{}
	}

	statusPage, err := s.dbService.GetStatusPageByCustomDomain(ctx, host)
	if err != nil || statusPage == nil {
		return customDomainResolution{}
	}

	// From here on the host IS one of ours: a live status page holds it. Even
	// when it cannot be served, the request must not fall through to the
	// instance's own-host routing.
	if statusPage.CustomDomainVerifiedAt == nil {
		return customDomainResolution{known: true, reason: reasonUnverified}
	}

	// A password-protected page IS served on its custom domain — that is where
	// the unlock form has to appear. The API behind it stays gated; only the
	// SPA shell is routed here.
	if !statuspagelock.Visible(statusPage) {
		return customDomainResolution{known: true, reason: reasonUnavailable}
	}

	org, err := s.dbService.GetOrganization(ctx, statusPage.OrganizationUID)
	if err != nil || org == nil {
		return customDomainResolution{known: true, reason: reasonUnavailable}
	}

	return customDomainResolution{page: &resolvedCustomDomain{
		UID:          statusPage.UID,
		OrgSlug:      org.Slug,
		Slug:         statusPage.Slug,
		Name:         statusPage.Name,
		Description:  statusPage.Description,
		Visibility:   statusPage.Visibility,
		EmbedOrigins: s.orgEmbedOrigins(ctx, org.UID),
	}}
}

// customDomainUnavailableRetryAfter is the Retry-After hint on the
// not-currently-served page. It matches the re-verification sweep's cadence:
// telling a crawler to come back sooner than the state can possibly change is
// noise.
const customDomainUnavailableRetryAfter = "21600"

// serveCustomDomainUnavailable answers a request on a custom domain that this
// installation knows about but is not currently serving.
//
// This is the HTTP half of "never fail at the TLS handshake for a domain we
// hold a certificate for" (spec 2026-08-23-03) and of the older acceptance
// criterion it makes satisfiable at all: an unverified, removed or expired
// domain must degrade to a CLEAR MESSAGE, not to a browser security
// interstitial. It is also what stops the operator dashboard from being served
// on a customer's hostname once the mapping stops being servable.
//
// 503 rather than 404: the domain is configured, the page exists, and this is a
// temporary state that fixing DNS resolves. A 404 would invite search engines
// to drop the page permanently.
func serveCustomDomainUnavailable(writer http.ResponseWriter, req *http.Request, host, reason string) {
	detail := "This domain is not currently verified for this status page."
	if reason == reasonUnavailable {
		detail = "The status page for this domain is not currently available."
	}

	writer.Header().Set("Retry-After", customDomainUnavailableRetryAfter)
	// Never cached: the state flips the moment DNS is fixed or an operator
	// clicks Verify, and a cached error page would outlive the fix.
	writer.Header().Set("Cache-Control", "no-store")
	writer.Header().Set("X-Robots-Tag", "noindex")
	writer.WriteHeader(http.StatusServiceUnavailable)

	if req.Method == http.MethodHead {
		return
	}

	if !strings.Contains(req.Header.Get("Accept"), "text/html") {
		writer.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(writer, "Status page unavailable\n\n"+detail+"\n")

		return
	}

	writer.Header().Set("Content-Type", contentTypeHTML)
	_, _ = io.WriteString(writer, customDomainUnavailableHTML(host, detail))
}

// customDomainUnavailableHTML renders the message. Self-contained on purpose:
// the page has to render on a hostname whose SPA assets we are deliberately not
// serving, so it can depend on nothing.
func customDomainUnavailableHTML(host, detail string) string {
	return `<!doctype html>
<html lang="en"><head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>Status page unavailable</title>
<style>
:root{color-scheme:light dark}
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;
font:16px/1.6 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;background:#fafafa;color:#18181b}
@media (prefers-color-scheme:dark){body{background:#09090b;color:#fafafa}}
main{max-width:34rem;padding:2rem;text-align:center}
h1{font-size:1.25rem;margin:0 0 .75rem}
code{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:.9em}
p{margin:.5rem 0;opacity:.85}
</style></head>
<body><main>
<h1>Status page unavailable</h1>
<p>` + html.EscapeString(detail) + `</p>
<p><code>` + html.EscapeString(host) + `</code></p>
<p>If you administer this page, check that the domain's DNS record still points here, then re-verify it.</p>
</main></body></html>
`
}

// serveCustomHost allowlist-routes a request on a resolved custom host. Only the
// status0 SPA, its assets, and the public API endpoints it needs are served;
// everything else (dash0, docs, auth, the rest of /api) is 404.
func (s *Server) serveCustomHost(writer http.ResponseWriter, req *http.Request, page *resolvedCustomDomain) {
	reqPath := req.URL.Path

	switch {
	case reqPath == "/robots.txt":
		// Not the status SPA: a custom domain is never solidping.io, so this
		// is the Disallow-all robots.txt (see serveRobotsTxt).
		_ = s.serveRobotsTxt(writer, req)
	case reqPath == routeLegacyStatus0 || strings.HasPrefix(reqPath, routeLegacyStatus0+"/"):
		// The retired prefix, on the customer's own host: a permanent redirect
		// to the same path under /s, on the SAME host, query preserved. There
		// is deliberately exactly ONE code path serving the status SPA here —
		// aliasing both prefixes would mean two URLs serving identical content
		// on a customer's domain, and the asset-exists / sp-page bootstrap
		// logic below maintained on two prefixes forever.
		serveLegacyStatusRedirect(writer, req)
	case reqPath == routeStatus || strings.HasPrefix(reqPath, routeStatus+"/"):
		// The SPA is built with the /s base, so its asset URLs keep working
		// on the custom host. Real files are served as normal static assets.
		//
		// Anything under /s that is NOT a file is an SPA route, and must go
		// through the index handler below so it gets the sp-page bootstrap tag.
		// Serving it statically returns the bare shell, and the SPA — finding no
		// tag to tell it which page it is on — falls back to its generic
		// "Visit a specific status page" landing. That is what made
		// https://<custom-host>/status0/ render an empty page while "/" worked.
		if s.status0StaticAssetExists(reqPath) {
			_ = s.serveStatus0Static(writer, req)

			return
		}

		s.serveStatus0IndexForCustomHost(writer, req, page)
	case strings.HasPrefix(reqPath, routeEmbed):
		// Straight to the router: /embed/v1/widget.js is public, versioned and
		// frozen by contract, and the summary endpoint it polls is already
		// allowlisted below. Without this the default branch below hands the
		// request to the status SPA, and the customer's <script> tag receives
		// text/html — which fails to parse, silently, on their site.
		s.router.ServeHTTP(writer, req.WithContext(statuspagekiosk.WithoutMemberAccess(req.Context())))
	case strings.HasPrefix(reqPath, statuspageassets.PublicPathPrefix):
		// The page's logo and favicon (`logoUrl` / `faviconUrl` are same-origin
		// paths). Without this the default branch answers with the SPA shell and
		// the browser gets text/html for an image. Scoped to the resolved page:
		// another page's or org's asset is a 404 on this host.
		s.router.ServeHTTP(writer, req.WithContext(files.WithStatusPageScope(req.Context(), page.UID)))
	case strings.HasPrefix(reqPath, "/api/"):
		if isCustomHostAPIAllowed(reqPath) {
			// No member access on a custom domain (spec 2026-11-27-01): the
			// dashboard session is host-only on the app host, so a `private`
			// page stays a 404 here whatever credential the request carries.
			s.router.ServeHTTP(writer, req.WithContext(statuspagekiosk.WithoutMemberAccess(req.Context())))
		} else {
			http.NotFound(writer, req)
		}
	case isCustomHostForbidden(reqPath):
		http.NotFound(writer, req)
	default:
		// "/" and any other non-asset SPA path render the status page in place
		// with host-resolved metadata (address bar stays on the custom host).
		s.serveStatus0IndexForCustomHost(writer, req, page)
	}
}

// isCustomHostAPIAllowed reports whether an /api path is one of the public
// endpoints the status0 SPA needs on a custom host (public status-page view +
// feed, subscribe/confirm/unsubscribe, badges). Everything else under /api is
// denied. Authed admin routes that happen to match still enforce their own auth
// middleware, so they answer 401 rather than leaking data.
func isCustomHostAPIAllowed(reqPath string) bool {
	switch {
	// The status page footer renders the build it is talking to
	// (status-page-view.tsx -> useVersion), so the SPA needs these two on a
	// custom host as much as on the installation's own. Both are already
	// unauthenticated on every host and carry no per-org data.
	//
	// Matched exactly rather than by an /api/mgmt/ prefix: that group also
	// holds /limits, POST /report and the super-admin /memory and
	// /scheduling/* endpoints, and a prefix would quietly expose whatever is
	// added there next.
	case reqPath == routeMgmtVersion, reqPath == routeMgmtHealth:
		return true
	case strings.HasPrefix(reqPath, "/api/v1/status-pages/"):
		return true
	case strings.HasPrefix(reqPath, "/api/v1/public/status-subscribers/"):
		return true
	case strings.HasPrefix(reqPath, "/api/v1/orgs/") && strings.HasSuffix(reqPath, "/subscribers"):
		return true
	case strings.HasPrefix(reqPath, "/api/v1/orgs/") &&
		strings.Contains(reqPath, "/checks/") && strings.Contains(reqPath, "/badges/"):
		return true
	default:
		return false
	}
}

// serveLegacyStatusRedirect answers a /status0 request on a resolved custom
// host with a 301 onto the same path under /s, on the same host. Relative
// Location, so the browser stays on the customer's domain.
func serveLegacyStatusRedirect(writer http.ResponseWriter, req *http.Request) {
	location := routeStatus + strings.TrimPrefix(req.URL.EscapedPath(), routeLegacyStatus0)
	if req.URL.RawQuery != "" {
		location += "?" + req.URL.RawQuery
	}

	http.Redirect(writer, req, location, http.StatusMovedPermanently)
}

// status0StaticAssetExists reports whether a /s path maps to a real file
// in the embedded SPA bundle. It is how an asset request is told apart from an
// SPA route, without guessing from file extensions.
//
// index.html is deliberately excluded: requesting it directly is an SPA entry
// point, not an asset fetch, so it needs the sp-page tag injected like any
// other route.
func (s *Server) status0StaticAssetExists(reqPath string) bool {
	rel := strings.TrimPrefix(reqPath, routeStatus)
	rel = strings.TrimPrefix(rel, "/")

	if rel == "" || rel == "index.html" {
		return false
	}

	info, err := fs.Stat(s.status0FSOrDefault(), path.Join("status0res", rel))
	if err != nil {
		return false
	}

	return !info.IsDir()
}

// isCustomHostForbidden reports whether a path must always 404 on a custom host
// (the operator dashboard, docs, and the OpenAPI/metrics surfaces).
//
// Every prefix is matched exact-or-followed-by-slash, never by a bare
// strings.HasPrefix: "/d" as a raw prefix would also swallow "/docs" and
// "/demo", which is the one way this goes wrong. The retired "/dash0" stays in
// the list alongside "/d" — a customer's status domain must never redirect a
// visitor into the SolidPing dashboard, not even via the legacy hop.
func isCustomHostForbidden(reqPath string) bool {
	return matchesRoute(reqPath, routeDash) ||
		matchesRoute(reqPath, routeLegacyDash0) ||
		matchesRoute(reqPath, routeDocs) ||
		matchesRoute(reqPath, routeDemo) ||
		reqPath == "/openapi" || reqPath == "/openapi.yaml" ||
		reqPath == routeMetrics ||
		matchesRoute(reqPath, routeAgentRegistry)
}

// matchesRoute reports whether reqPath IS route or lives under it, without ever
// matching a longer sibling segment ("/docs" is not under "/d").
func matchesRoute(reqPath, route string) bool {
	return reqPath == route || strings.HasPrefix(reqPath, route+"/")
}

// serveStatus0IndexForCustomHost serves the status0 SPA index with per-page
// OG/Twitter metadata and the sp-page bootstrap tag resolved from the host.
func (s *Server) serveStatus0IndexForCustomHost(
	writer http.ResponseWriter, req *http.Request, page *resolvedCustomDomain,
) {
	data, err := fs.ReadFile(s.status0FSOrDefault(), path.Join("status0res", "index.html"))
	if err != nil {
		http.Error(writer, "File not found", http.StatusNotFound)

		return
	}

	meta := s.status0MetaForCustomHost(req, page)

	// The shell's <html lang> follows the page's language setting. The same
	// public lookup feeds the no-JS snapshot (issue #1296): a password page,
	// unlocked or not, never gets one — the lookup does not install the unlock
	// grant, and injectStatus0NoScript renders `public` pages only.
	var livePage *statuspages.StatusPageResponse
	if s.statusPagesService != nil {
		if found, err := s.lookupPublicStatusPage(req, page.OrgSlug, page.Slug); err == nil {
			livePage = &found

			if found.Language != nil {
				meta.Language = i18n.Normalize(*found.Language)
			}
		}
	}

	doc := injectStatus0Meta(string(data), &meta)

	if livePage != nil {
		doc = injectStatus0NoScript(req, doc, livePage, page.OrgSlug)
	}

	data = []byte(doc)

	statuspagecache.Apply(writer.Header(), page.Visibility, statuspagecache.PageMaxAge)
	// On a custom domain the document origin IS the application origin, so
	// the status-page policy matters here at least as much as on /s/.
	s.applyStatusPageHeaders(writer, true, page.EmbedOrigins)
	writer.Header().Set("Content-Type", contentTypeHTML)
	_, _ = writer.Write(data)
}

// status0MetaForCustomHost builds the OG metadata for a custom-host page,
// including the sp-page tag the SPA reads to render the right page without
// navigating. OG URLs use the custom-host origin.
func (s *Server) status0MetaForCustomHost(req *http.Request, page *resolvedCustomDomain) ogMetadata {
	description := ogFallbackDescription
	if page.Description != nil && strings.TrimSpace(*page.Description) != "" {
		description = *page.Description
	}

	origin := requestOrigin(req)

	return ogMetadata{
		Title:       page.Name + ogTitleSuffix,
		Description: description,
		URL:         origin + "/",
		Image:       origin + ogDefaultImagePath,
		Page:        page.OrgSlug + "/" + page.Slug,
		Manifest:    statuspages.ManifestPath(page.OrgSlug, page.Slug),
		AppTitle:    page.Name,
	}
}
