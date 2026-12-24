package app

import (
	"html"
	"net/http"
	"regexp"
	"strings"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/statuspages"
	"github.com/fclairamb/solidping/server/internal/i18n"
)

// Open Graph / Twitter Card constants for status0 link previews.
const (
	// ogSiteName is the og:site_name value for every status page.
	ogSiteName = "SolidPing"
	// ogFallbackDescription is used when a status page has no description set.
	ogFallbackDescription = "Live status, uptime and incident history."
	// ogTitleSuffix is appended to the page name to build the <title>/og:title.
	ogTitleSuffix = " — Status"
	// ogDefaultImagePath is the request-relative path of the branded fallback
	// preview image shipped in the status0 assets (1200×630 PNG).
	ogDefaultImagePath = config.StatusBasePath + "/og-default.png"
	// ogTwitterCard is "summary_large_image" because a 1200×630 image ships.
	ogTwitterCard = "summary_large_image"

	schemeHTTP  = "http"
	schemeHTTPS = "https"
)

// status0TitleTagRegexp matches the static <title>…</title> in the status0
// index.html so it can be replaced by the per-page title. Case-insensitive and
// non-greedy; the head only ever contains a single title tag.
var status0TitleTagRegexp = regexp.MustCompile(`(?is)<title>.*?</title>`)

// status0ManifestLinkRegexp matches the static manifest link of the status0
// index.html, whatever base Vite rebased its href onto.
var status0ManifestLinkRegexp = regexp.MustCompile(`(?is)<link\s+rel="manifest"[^>]*>`)

// status0HTMLTagRegexp matches the opening <html …> tag so its lang attribute
// can be rewritten to the page's language. Tolerant to attribute order and
// quoting; matches only the opening tag, never </html>.
var status0HTMLTagRegexp = regexp.MustCompile(`(?is)<html\b[^>]*>`)

// status0LangAttrRegexp matches a lang attribute (any quoting, or unquoted)
// inside a matched <html …> opening tag.
var status0LangAttrRegexp = regexp.MustCompile(`(?i)\slang\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)

// ogMetadata holds the resolved Open Graph / Twitter Card values injected into
// a status page's served index.html.
type ogMetadata struct {
	Title       string
	Description string
	URL         string
	Image       string
	// Page, when set ("{org}/{slug}"), emits an extra <meta name="sp-page">
	// tag the status0 SPA reads to render a page resolved from the request host
	// (custom domains) rather than from the URL path. Empty on path-based
	// serving, so the tag never appears there.
	Page string
	// Manifest, when set, is the path of the page's own web app manifest. It
	// replaces the shell's static manifest link, so a page added to a phone's
	// home screen keeps its name and reopens on itself (issue #1397). Empty
	// keeps the static manifest, which has no start_url either.
	Manifest string
	// AppTitle is the home-screen label iOS offers (apple-mobile-web-app-title).
	AppTitle string
	// Language is the page's normalized BCP-47 language tag. When set, the
	// served shell's <html lang> is rewritten to it (WCAG 3.1.1), so crawlers,
	// translation tools and screen readers see the page language in the
	// initial HTML. The client-side sync in app.tsx stays as the fallback for
	// in-app switches. Empty leaves the shell's lang untouched.
	Language string
}

// statusPagePathParts extracts (org, slug) from a status0 request path whose
// status base prefix has already been stripped. It matches only the two
// status-page route shapes:
//
//	/:org        -> (org, "",   true)  // organization default page
//	/:org/:slug  -> (org, slug, true)  // specific page
//
// The root, empty segments, and any path with three or more segments return
// ok=false so their served head stays generic.
func statusPagePathParts(reqPath string) (string, string, bool) {
	trimmed := strings.Trim(reqPath, "/")
	if trimmed == "" {
		return "", "", false
	}

	segments := strings.Split(trimmed, "/")
	for _, segment := range segments {
		if segment == "" {
			return "", "", false
		}
	}

	switch len(segments) {
	case 1:
		return segments[0], "", true
	case 2:
		return segments[0], segments[1], true
	default:
		return "", "", false
	}
}

// requestScheme resolves the request scheme, preferring the first token of a
// proxy-set X-Forwarded-Proto, then the TLS state, defaulting to http.
func requestScheme(req *http.Request) string {
	if proto := req.Header.Get("X-Forwarded-Proto"); proto != "" {
		if idx := strings.IndexByte(proto, ','); idx != -1 {
			proto = proto[:idx]
		}

		if proto = strings.TrimSpace(proto); proto != "" {
			return proto
		}
	}

	if req.TLS != nil {
		return schemeHTTPS
	}

	return schemeHTTP
}

// requestOrigin builds the "scheme://host" origin for a request, used to make
// og:url and og:image absolute (crawlers generally require absolute URLs).
func requestOrigin(req *http.Request) string {
	return requestScheme(req) + "://" + req.Host
}

// buildStatus0MetaTags renders the escaped <title> plus Open Graph / Twitter
// Card / description meta tags for a status page. Every dynamic value is
// HTML-escaped.
func buildStatus0MetaTags(meta *ogMetadata) string {
	var builder strings.Builder

	writeTag := func(tag string) {
		builder.WriteString("    ")
		builder.WriteString(tag)
		builder.WriteString("\n")
	}

	title := html.EscapeString(meta.Title)
	description := html.EscapeString(meta.Description)

	writeTag("<title>" + title + "</title>")
	writeTag(`<meta name="description" content="` + description + `" />`)
	writeTag(`<meta property="og:title" content="` + title + `" />`)
	writeTag(`<meta property="og:description" content="` + description + `" />`)
	writeTag(`<meta property="og:type" content="website" />`)
	writeTag(`<meta property="og:site_name" content="` + ogSiteName + `" />`)

	if meta.URL != "" {
		writeTag(`<meta property="og:url" content="` + html.EscapeString(meta.URL) + `" />`)
	}

	if meta.Image != "" {
		writeTag(`<meta property="og:image" content="` + html.EscapeString(meta.Image) + `" />`)
	}

	writeTag(`<meta name="twitter:card" content="` + ogTwitterCard + `" />`)
	writeTag(`<meta name="twitter:title" content="` + title + `" />`)
	writeTag(`<meta name="twitter:description" content="` + description + `" />`)

	if meta.Image != "" {
		writeTag(`<meta name="twitter:image" content="` + html.EscapeString(meta.Image) + `" />`)
	}

	// sp-page is the custom-host bootstrap hint: the SPA renders {org}/{slug}
	// in place (without navigating) when this tag is present.
	if meta.Page != "" {
		writeTag(`<meta name="sp-page" content="` + html.EscapeString(meta.Page) + `" />`)
	}

	if meta.AppTitle != "" {
		writeTag(`<meta name="apple-mobile-web-app-title" content="` + html.EscapeString(meta.AppTitle) + `" />`)
	}

	return builder.String()
}

// rewriteHTMLLang replaces the lang attribute of the document's opening
// <html …> tag with lang. Other attributes (translate="no", xmlns, …) are kept
// byte-for-byte, whatever their order. When the tag has no lang attribute, one
// is added. lang is HTML-escaped, so a crafted page language cannot break out
// of the attribute. A document without an <html> tag is returned unchanged.
func rewriteHTMLLang(htmlDoc, lang string) string {
	loc := status0HTMLTagRegexp.FindStringIndex(htmlDoc)
	if loc == nil {
		return htmlDoc
	}

	tag := status0LangAttrRegexp.ReplaceAllString(
		htmlDoc[loc[0]:loc[1]],
		` lang="`+html.EscapeString(lang)+`"`,
	)

	return htmlDoc[:loc[0]] + tag + htmlDoc[loc[1]:]
}

// injectStatus0Meta rewrites a status0 index.html head with per-page metadata:
// it drops the static <title>, splices the rendered meta block in just before
// </head>, and — when the page has a language — rewrites the <html lang> to it.
// If there is no </head> the document is returned unchanged.
func injectStatus0Meta(htmlDoc string, meta *ogMetadata) string {
	block := buildStatus0MetaTags(meta)

	htmlDoc = status0TitleTagRegexp.ReplaceAllString(htmlDoc, "")

	if meta.Language != "" {
		htmlDoc = rewriteHTMLLang(htmlDoc, meta.Language)
	}

	if meta.Manifest != "" {
		link := `<link rel="manifest" href="` + html.EscapeString(meta.Manifest) + `" />`
		htmlDoc = status0ManifestLinkRegexp.ReplaceAllLiteralString(htmlDoc, link)
	}

	idx := strings.LastIndex(htmlDoc, "</head>")
	if idx == -1 {
		return htmlDoc
	}

	return htmlDoc[:idx] + block + htmlDoc[idx:]
}

// status0MetaForPath resolves the Open Graph metadata for a status0 request
// whose index.html fallback is about to be served. reqPath is the request path
// with its status base prefix already stripped.
//
// It returns ok=false — and the caller then serves the unmodified generic head
// — for the root, non-status-page paths, and any org/page that does not resolve
// to an enabled, public status page. The public lookups (ViewStatusPage /
// ViewDefaultStatusPage) already return ErrStatusPageNotFound for disabled and
// private pages, so a missing page and a private page produce byte-for-byte
// identical responses and metadata cannot be used to probe page existence.
func (s *Server) status0MetaForPath(req *http.Request, reqPath string) (ogMetadata, bool) {
	page, orgSlug, ok := s.status0PageForPath(req, reqPath)
	if !ok {
		return ogMetadata{}, false
	}

	return status0MetaForPage(req, &page, orgSlug), true
}

// status0PageForPath resolves the public status page a status0 shell request
// names, and the org slug from its path. The same lookup feeds the Open Graph
// tags and the no-JS snapshot (status0_noscript.go), so the shell reads the
// page once.
func (s *Server) status0PageForPath(
	req *http.Request, reqPath string,
) (statuspages.StatusPageResponse, string, bool) {
	if s.statusPagesService == nil {
		return statuspages.StatusPageResponse{}, "", false
	}

	org, slug, ok := statusPagePathParts(reqPath)
	if !ok {
		return statuspages.StatusPageResponse{}, "", false
	}

	page, err := s.lookupPublicStatusPage(req, org, slug)
	if err != nil {
		return statuspages.StatusPageResponse{}, "", false
	}

	return page, org, true
}

// status0MetaForPage builds the Open Graph metadata of a resolved page.
func status0MetaForPage(req *http.Request, page *statuspages.StatusPageResponse, orgSlug string) ogMetadata {
	description := ogFallbackDescription
	if page.Description != nil && strings.TrimSpace(*page.Description) != "" {
		description = *page.Description
	}

	// The shell's <html lang> follows the page's language setting, normalized
	// like the no-JS snapshot's ("pt_BR" becomes "pt-BR"). A page without a
	// language keeps the shell's default.
	var lang string
	if page.Language != nil {
		lang = i18n.Normalize(*page.Language)
	}

	origin := requestOrigin(req)

	return ogMetadata{
		Title:       page.Name + ogTitleSuffix,
		Description: description,
		URL:         origin + req.URL.Path,
		Image:       origin + ogDefaultImagePath,
		Manifest:    statuspages.ManifestPath(orgSlug, page.Slug),
		AppTitle:    page.Name,
		Language:    lang,
	}
}

// lookupPublicStatusPage resolves a status page by org (+ optional slug) via the
// same public lookups the API uses. An empty slug resolves the org's default
// page. Both paths enforce enabled + public visibility and return
// ErrStatusPageNotFound otherwise.
func (s *Server) lookupPublicStatusPage(
	req *http.Request, org, slug string,
) (statuspages.StatusPageResponse, error) {
	// The shell reads the page's name and description for the OG tags, and
	// its live status, sections, incidents, maintenance and uptime bars for
	// the no-JS snapshot. It asks for exactly what status0's own prefetch asks
	// for next (`include=availability,responseTime`, index.html), so the two
	// share one memo entry and a JavaScript visitor costs no extra query.
	noExtras := statuspages.ViewOptions{Availability: true, ResponseTime: true}

	if slug == "" {
		return s.statusPagesService.ViewDefaultStatusPage(req.Context(), org, noExtras)
	}

	return s.statusPagesService.ViewStatusPage(req.Context(), org, slug, noExtras)
}
