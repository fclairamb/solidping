// Package emailpreview provides a dev/test-only HTTP route that renders any
// shipped email template with fixture data in the browser, so the design
// pass in server/internal/email/templates/ can be iterated on visually
// without round-tripping through SMTP (spec D5). Gated on SP_RUNMODE=test,
// mirroring the existing /api/test/* cluster in internal/app/server.go — not
// compiled out, just 404s outside test mode.
package emailpreview

import (
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/i18n"
)

// previewPathPrefix is the route prefix the index echoes back so the dashboard
// does not rebuild the URL shape by hand.
const previewPathPrefix = "/api/mgmt/email-preview/"

// darkMediaQueryRE matches the dark-mode media query base.html ships, in the
// shape premailer re-serializes it to (it normalizes whitespace around the
// query, so this is deliberately tolerant of both spellings).
var darkMediaQueryRE = regexp.MustCompile(`@media\s*\(\s*prefers-color-scheme\s*:\s*dark\s*\)`)

// forceDarkScheme makes the template's dark block unconditional.
//
// An <iframe> cannot be told to report prefers-color-scheme: dark to the
// document it hosts, so the preview page has no way to see the dark rendering
// on its own. Rewriting the media query to `@media all` activates EXACTLY the
// CSS a dark-mode client would apply — the preview stays a view of the shipped
// template rather than a second palette that can silently drift from it.
func forceDarkScheme(html string) string {
	return darkMediaQueryRE.ReplaceAllLiteralString(html, "@media all")
}

// forceLightScheme switches the dark block off. The iframe follows the
// viewer's OS scheme, so without this a dark-OS viewer sees the dark rendering
// under the "light" choice. Only an explicit colorScheme=light does it; the
// bare URL keeps serving the shipped template.
func forceLightScheme(html string) string {
	return darkMediaQueryRE.ReplaceAllLiteralString(html, "@media not all")
}

// schemeLight is the explicit light value of ?colorScheme.
const schemeLight = "light"

// localeParam is the query parameter that picks the preview language.
const localeParam = "locale"

// errLocaleMessage is the 400 body of an unsupported ?locale.
//
//nolint:gochecknoglobals // derived once from the supported set at init.
var errLocaleMessage = "locale must be one of " + strings.Join(i18n.Supported(), ", ")

// localeFromQuery reads ?locale=<an exact supported code>. Absent means
// English, the rendering the mailer produces for a reader it knows nothing
// about; any other value (including a full tag like fr-FR or pt-BR's bare
// "pt") is refused, so a typo is a 400 rather than a silent English preview.
func localeFromQuery(req *http.Request) (i18n.Locale, bool) {
	raw := req.URL.Query().Get(localeParam)
	if raw == "" {
		return i18n.Default, true
	}

	if !slices.Contains(i18n.Supported(), raw) {
		return i18n.Default, false
	}

	return i18n.New(raw, ""), true
}

// Handler serves GET /api/mgmt/email-preview and
// GET /api/mgmt/email-preview/{template}.
type Handler struct {
	base.HandlerBase
	formatter email.Formatter
}

// NewHandler creates a new preview handler. formatter is the same
// email.Formatter used by the real send path (services.Registry.EmailFormatter)
// — the preview is provably identical rendering, not a reimplementation.
func NewHandler(formatter email.Formatter, cfg *config.Config) *Handler {
	return &Handler{
		HandlerBase: base.NewHandlerBase(cfg),
		formatter:   formatter,
	}
}

// Preview renders a template with fixture data.
// GET /api/mgmt/email-preview/{template}?format=html|text (default html)
// &colorScheme=light|dark (default light)&locale=<an exact supported code>
// (default en).
//
// colorScheme only affects the HTML format: `dark` activates the template's
// own prefers-color-scheme block (see forceDarkScheme) so the dashboard can
// review the dark rendering inside an iframe. The plaintext part has no
// styling to switch, and is served unchanged either way.
func (h *Handler) Preview(writer http.ResponseWriter, req *http.Request) error {
	templateName := httpx.Param(req, "template")

	loc, ok := localeFromQuery(req)
	if !ok {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, errLocaleMessage)
	}

	data, ok := fixtureFor(templateName, loc)
	if !ok {
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeNotFound,
			"Unknown template '"+templateName+"'. See emailpreview.fixtures for the supported list.")
	}

	subject, html, text, err := h.formatter.Format(templateName, loc, data)
	if err != nil {
		return h.WriteInternalError(writer, req, err)
	}

	format := req.URL.Query().Get("format")
	if format == "" {
		format = "html"
	}

	colorScheme := req.URL.Query().Get("colorScheme")
	if colorScheme == "" {
		colorScheme = schemeLight
	}

	if colorScheme != schemeLight && colorScheme != "dark" {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError,
			"colorScheme must be 'light' or 'dark'")
	}

	switch format {
	case "html":
		if colorScheme == "dark" {
			html = forceDarkScheme(html)
		} else if req.URL.Query().Get("colorScheme") == schemeLight {
			html = forceLightScheme(html)
		}

		writer.Header().Set("Content-Type", "text/html; charset=utf-8")
		writer.Header().Set("Cache-Control", "no-store")
		writer.WriteHeader(http.StatusOK)
		_, writeErr := writer.Write([]byte(html))

		return writeErr
	case "text":
		writer.Header().Set("Content-Type", "text/plain; charset=utf-8")
		writer.Header().Set("Cache-Control", "no-store")
		writer.WriteHeader(http.StatusOK)

		body := text
		if body == "" {
			body = "(this template defines no {{define \"text\"}} block — subject would be: " + subject + ")"
		}

		_, writeErr := writer.Write([]byte(body))

		return writeErr
	default:
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError,
			"format must be 'html' or 'text'")
	}
}

// TemplateSummary is one row of the preview index. Names are camelCase per the
// repo's REST conventions; `template` is the on-disk file name, which is also
// the path segment the per-template preview route takes.
type TemplateSummary struct {
	Template string `json:"template"`
	// Subject is the rendered {{define "subject"}} block, "" when the template
	// defines none. Rendered through the real Format() path, so what the index
	// lists is what the mailer would send.
	Subject string `json:"subject"`
	// HasText reports whether the template ships a {{define "text"}} block. The
	// UI uses it to disable the text toggle rather than showing a placeholder.
	HasText bool `json:"hasText"`
	// PreviewURL is the HTML preview URL for this template (append
	// &format=text for the plaintext part).
	PreviewURL string `json:"previewUrl"`
	// Error is the render failure message when this template could not be
	// rendered with its fixture. Non-empty here is a real bug (a view-model /
	// template key mismatch) — the index reports it instead of failing the
	// whole listing, so one broken template does not blind the catalog.
	Error string `json:"error,omitempty"`
}

// Index lists every previewable template with its rendered subject.
// GET /api/mgmt/email-preview?locale=en|fr|de|es (default en): the subjects
// are rendered in that language.
func (h *Handler) Index(writer http.ResponseWriter, req *http.Request) error {
	loc, ok := localeFromQuery(req)
	if !ok {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, errLocaleMessage)
	}

	names := FixtureTemplateNames()
	summaries := make([]TemplateSummary, 0, len(names))

	for _, name := range names {
		summaries = append(summaries, h.summarize(name, loc))
	}

	return h.WriteJSON(writer, http.StatusOK, map[string]any{"data": summaries})
}

// summarize renders one template with its fixture to extract the subject line
// and whether a plaintext part exists.
func (h *Handler) summarize(name string, loc i18n.Locale) TemplateSummary {
	summary := TemplateSummary{
		Template:   name,
		PreviewURL: previewPathPrefix + name,
	}

	data, ok := fixtureFor(name, loc)
	if !ok {
		summary.Error = "no fixture"

		return summary
	}

	subject, _, text, err := h.formatter.Format(name, loc, data)
	if err != nil {
		summary.Error = err.Error()

		return summary
	}

	summary.Subject = subject
	summary.HasText = text != ""

	return summary
}
