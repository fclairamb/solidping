package statussubscribers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"time"

	"golang.org/x/text/language"

	"github.com/fclairamb/solidping/server/internal/atomfeed"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/statuspages"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/i18n"
	"github.com/fclairamb/solidping/server/internal/securityheaders"
	"github.com/fclairamb/solidping/server/internal/statuspagecache"
	"github.com/fclairamb/solidping/server/internal/statuspagekiosk"
	"github.com/fclairamb/solidping/server/internal/statuspagelock"
)

// Response/validation field names used more than once.
const (
	respKeyData    = "data"
	fieldURL       = "url"
	fieldChannel   = "channel"
	fieldBodyInput = "body"
)

// Handler provides HTTP handlers for subscriber management + the Atom feed.
type Handler struct {
	base.HandlerBase
	svc       *Service
	dbService db.Service
	sender    email.Sender
	formatter email.Formatter
	cfg       *config.Config
	logger    *slog.Logger
}

// NewHandler creates a new status subscribers handler.
func NewHandler(
	service *Service, dbService db.Service, sender email.Sender, formatter email.Formatter, cfg *config.Config,
) *Handler {
	return &Handler{
		HandlerBase: base.NewHandlerBase(cfg),
		svc:         service,
		dbService:   dbService,
		sender:      sender,
		formatter:   formatter,
		cfg:         cfg,
		logger:      slog.Default(),
	}
}

func (h *Handler) baseURL() string {
	if h.cfg != nil && h.cfg.Server.BaseURL != "" {
		return h.cfg.Server.BaseURL
	}

	return "http://localhost:4000"
}

// clientIP resolves the caller's IP with the rate limiter's trusted-proxy
// rules, never the spoofable raw X-Forwarded-For.
func (h *Handler) clientIP(req *http.Request) string {
	trusted := 0
	if h.cfg != nil {
		trusted = h.cfg.Server.RateLimiting.TrustedProxies
	}

	return base.ExtractTrustedClientIP(req, trusted)
}

// Subscribe handles POST /api/v1/orgs/:org/status-pages/:statusPageUid/subscribers.
// Public, no auth. Always returns 202 on success. The confirm mail goes out
// only when the service says one is due: never for an already-confirmed
// address, never once a budget is spent (spec 2026-10-28-02).
func (h *Handler) Subscribe(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	statusPageUID := httpx.Param(req, "statusPageUid")

	var body SubscribeRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBodyInput, Message: "Invalid JSON format"},
		})
	}

	result, err := h.svc.Subscribe(req.Context(), orgSlug, statusPageUID, h.clientIP(req), &body)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	if result.NeedsConfirmMail() {
		h.sendConfirmMail(req.Context(), result)
	}

	return h.WriteJSON(writer, http.StatusAccepted, map[string]any{
		respKeyData: map[string]any{
			"status": "pending_confirmation",
		},
	})
}

// sendConfirmMail renders and sends the double opt-in confirmation. Failure is
// logged but never surfaced to the public caller (no PII echoes).
func (h *Handler) sendConfirmMail(ctx context.Context, result *SubscribeResult) {
	if h.sender == nil || h.formatter == nil {
		return
	}

	data := &MailData{
		PageName:   result.PageName,
		ConfirmURL: confirmURL(h.baseURL(), result.Subscriber.ConfirmToken),
	}

	viewModel := map[string]any{
		"PageName":   data.PageName,
		"ConfirmURL": data.ConfirmURL,
	}
	// Status page branding, honoring hide_branding — never the org's.
	email.ApplyStatusPageBranding(viewModel, data.PageName, result.PageLogoURL, result.PageHideBranding)

	loc := subscriberLocales(ctx, h.dbService)(result.Subscriber)

	subject, htmlBody, textBody, err := h.formatter.Format("status-subscriber-confirm.html", loc, viewModel)
	if err != nil {
		h.logger.ErrorContext(ctx, "status subscriber confirm mail formatting failed",
			"subscriberUid", result.Subscriber.UID, "error", err)

		return
	}

	// Deliberately NOT support-replyable: the confirm mail is the double-opt-in
	// proof, and it must keep the "this is automated" framing.
	msg := &email.Message{
		Recipients:       email.Recipients{To: []string{result.Subscriber.EmailAddress()}},
		Subject:          subject,
		HTML:             htmlBody,
		Text:             textBody,
		SupportReplyable: email.SupportReplyable("status-subscriber-confirm.html"),
		Locale:           loc.Lang(),
		Timezone:         loc.Timezone(),
	}

	if _, err := h.sender.Send(ctx, msg); err != nil {
		// Email is PII; log the opaque subscriber UID, never the address.
		h.logger.ErrorContext(ctx, "status subscriber confirm mail failed",
			"subscriberUid", result.Subscriber.UID, "error", err)
	}
}

// Confirm handles GET /api/v1/public/status-subscribers/confirm?token=… .
func (h *Handler) Confirm(writer http.ResponseWriter, req *http.Request) error {
	token := req.URL.Query().Get("token")
	// Read before Confirm consumes the token: nothing finds the row by it afterwards.
	loc := h.landingLocale(req, h.tokenSubscriber(req.Context(), token, false))

	result, err := h.svc.Confirm(req.Context(), token)
	if err != nil {
		return h.writeLandingError(writer, loc, err, token)
	}

	return h.writeLanding(writer, loc,
		loc.T("subscriber.landing.confirmed.title"),
		loc.T("subscriber.landing.confirmed.body", "page", result.PageName),
		h.statusPageURL(result.OrgSlug, result.PageSlug))
}

// Unsubscribe handles GET /api/v1/public/status-subscribers/unsubscribe?token=… .
func (h *Handler) Unsubscribe(writer http.ResponseWriter, req *http.Request) error {
	token := req.URL.Query().Get("token")
	// Read before Unsubscribe deletes the row: nothing finds it by token afterwards.
	loc := h.landingLocale(req, h.tokenSubscriber(req.Context(), token, true))

	result, err := h.svc.Unsubscribe(req.Context(), token)
	if err != nil {
		return h.writeLandingError(writer, loc, err, "")
	}

	return h.writeLanding(writer, loc,
		loc.T("subscriber.landing.unsubscribed.title"),
		loc.T("subscriber.landing.unsubscribed.body", "page", result.PageName),
		h.statusPageURL(result.OrgSlug, result.PageSlug))
}

// tokenSubscriber is the live subscriber a confirm (or, with unsubscribe, an
// unsubscribe) token points at, nil when none does. Confirm keeps the DB
// layer's hash + legacy-plaintext lookup; unsubscribe resolves through the
// service (signed token first, hash/legacy fallback after) so both signed
// link tokens and pre-migration random links work.
// resolveUnsubscribeSubscriber resolves a signed unsubscribe token; an expired
// genuine link still returns its subscriber so the landing page can offer a
// fresh one.
func (h *Handler) resolveUnsubscribeSubscriber(ctx context.Context, token string) *models.StatusPageSubscriber {
	sub, err := h.svc.ResolveUnsubscribeToken(ctx, token)
	if err == nil || errors.Is(err, ErrTokenExpired) {
		return sub
	}

	if !errors.Is(err, ErrInvalidToken) {
		h.logger.DebugContext(ctx, "status subscriber landing: token lookup failed", "error", err)
	}

	return nil
}

func (h *Handler) tokenSubscriber(ctx context.Context, token string, unsubscribe bool) *models.StatusPageSubscriber {
	if token == "" {
		return nil
	}

	if unsubscribe && h.svc != nil {
		return h.resolveUnsubscribeSubscriber(ctx, token)
	}

	if h.dbService == nil {
		return nil
	}

	sub, err := h.dbService.GetSubscriberByConfirmToken(ctx, token)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			h.logger.DebugContext(ctx, "status subscriber landing: token lookup failed", "error", err)
		}

		return nil
	}

	return sub
}

// landingLocale is the language of a landing page. For a subscriber, the one
// their mails are in (their account's, else the page's, else English), so a
// link lands on a page in the language of the mail it came from. A token that
// points at no subscriber, typically a link already used, names no page: the
// browser's Accept-Language stands in, else English.
func (h *Handler) landingLocale(req *http.Request, sub *models.StatusPageSubscriber) i18n.Locale {
	if sub != nil {
		return subscriberLocales(req.Context(), h.dbService)(sub)
	}

	return i18n.New(acceptLanguage(req.Header.Get("Accept-Language")), "")
}

// acceptLanguage is the most preferred language of an Accept-Language header
// that has a catalog, "" when none has one.
func acceptLanguage(header string) string {
	tags, _, err := language.ParseAcceptLanguage(header)
	if err != nil {
		return ""
	}

	for _, tag := range tags {
		if lang := i18n.Normalize(tag.String()); lang != "" {
			return lang
		}
	}

	return ""
}

func (h *Handler) statusPageURL(orgSlug, pageSlug string) string {
	if orgSlug == "" || pageSlug == "" {
		return ""
	}

	return fmt.Sprintf("%s%s/%s/%s", h.baseURL(), config.StatusBasePath, orgSlug, pageSlug)
}

// CreateEndpointSubscriber handles
// POST /api/v1/orgs/:org/status-pages/:statusPageUid/subscribers/endpoints
// (AUTHED).
//
// Deliberately operator-side: a visitor pasting an incoming-webhook URL has no
// verification story, and the URL is a credential that would then be accepted
// from anyone. The public email subscribe lives one path segment up.
//
// The `/endpoints` suffix is load-bearing, not decorative — see the route
// registration in app/server.go: chi silently overwrites a duplicate
// method+pattern, so these two handlers cannot share `…/subscribers`.
//
// The response carries the signing secret ONCE. That is the only moment it is
// ever readable; see CreateEndpointSubscriberResponse.
func (h *Handler) CreateEndpointSubscriber(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	statusPageUID := httpx.Param(req, "statusPageUid")

	var body CreateEndpointSubscriberRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBodyInput, Message: "Invalid JSON format"},
		})
	}

	created, err := h.svc.CreateEndpointSubscriber(req.Context(), orgSlug, statusPageUID, &body)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusCreated, map[string]any{respKeyData: created})
}

// ListSubscribers handles GET /api/v1/orgs/:org/status-pages/:statusPageUid/subscribers (authed).
func (h *Handler) ListSubscribers(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	statusPageUID := httpx.Param(req, "statusPageUid")

	subs, err := h.svc.ListSubscribers(req.Context(), orgSlug, statusPageUID)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, map[string]any{
		respKeyData: subs,
		"meta":      map[string]any{"count": len(subs)},
	})
}

// RemoveSubscriber handles DELETE /api/v1/orgs/:org/status-pages/:statusPageUid/subscribers/:uid (authed).
func (h *Handler) RemoveSubscriber(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	statusPageUID := httpx.Param(req, "statusPageUid")
	uid := httpx.Param(req, "uid")

	if err := h.svc.RemoveSubscriber(req.Context(), orgSlug, statusPageUID, uid); err != nil {
		return h.handleError(writer, req, err)
	}

	writer.WriteHeader(http.StatusNoContent)

	return nil
}

// handleError maps domain errors to HTTP responses (JSON).
func (h *Handler) handleError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found")
	case errors.Is(err, ErrStatusPageNotFound):
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeStatusPageNotFound, "Status page not found")
	case errors.Is(err, statuspagelock.ErrLocked):
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeStatusPageLocked,
			"This status page is password protected")
	case errors.Is(err, ErrSubscriberNotFound):
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeNotFound, "Subscriber not found")
	case errors.Is(err, ErrIncidentNotFound):
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeNotFound, "Incident not found")
	case errors.Is(err, ErrInvalidEmail):
		return h.WriteValidationError(writer, "Invalid email", []base.ValidationErrorField{
			{Name: "email", Message: "A valid email address is required"},
		})
	case errors.Is(err, ErrInvalidScope):
		return h.WriteValidationError(writer, "Invalid scope", []base.ValidationErrorField{
			{Name: "scope", Message: "Must be one of: page, incident"},
		})
	case errors.Is(err, ErrIncidentRequired):
		return h.WriteValidationError(writer, "Incident required", []base.ValidationErrorField{
			{Name: "incidentUid", Message: "incidentUid is required when scope is incident"},
		})
	case errors.Is(err, ErrInvalidChannel):
		return h.WriteValidationError(writer, "Invalid channel", []base.ValidationErrorField{
			{Name: fieldChannel, Message: "Must be one of: webhook, slack"},
		})
	case errors.Is(err, ErrPublicChannelNotAllowed):
		return h.WriteValidationError(writer, "Channel not available", []base.ValidationErrorField{
			{Name: fieldChannel, Message: "Public subscriptions are email-only. " +
				"Webhook and Slack deliveries are registered by an operator from the dashboard."},
		})
	case errors.Is(err, ErrEndpointRequired):
		return h.WriteValidationError(writer, "Endpoint required", []base.ValidationErrorField{
			{Name: fieldURL, Message: "A delivery URL is required"},
		})
	case errors.Is(err, ErrSlackWebhookExpected):
		return h.WriteValidationError(writer, "Slack webhook expected", []base.ValidationErrorField{
			{Name: fieldURL, Message: "A Slack incoming-webhook URL (https://hooks.slack.com/...) is required"},
		})
	case errors.Is(err, ErrInvalidEndpointURL):
		return h.WriteValidationError(writer, "Invalid endpoint URL", []base.ValidationErrorField{
			{Name: fieldURL, Message: "Must be an https URL pointing at a publicly reachable host"},
		})
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// writeLandingError renders an HTML landing page for token failures.
func (h *Handler) writeLandingError(
	writer http.ResponseWriter, loc i18n.Locale, err error, token string,
) error {
	if errors.Is(err, ErrTokenExpired) && h.svc.linkMailer != nil {
		return h.writeFreshLinkOffer(writer, loc, token)
	}

	if errors.Is(err, ErrTokenExpired) {
		err = ErrInvalidToken
	}

	if errors.Is(err, ErrInvalidToken) {
		return h.writeLandingStatus(writer, loc, http.StatusBadRequest,
			loc.T("subscriber.landing.expired.title"),
			loc.T("subscriber.landing.expired.body"), "")
	}

	return h.writeLandingStatus(writer, loc, http.StatusInternalServerError,
		loc.T("subscriber.landing.failed.title"),
		loc.T("subscriber.landing.failed.body"), "")
}

func (h *Handler) writeLanding(writer http.ResponseWriter, loc i18n.Locale, title, body, pageURL string) error {
	return h.writeLandingStatus(writer, loc, http.StatusOK, title, body, pageURL)
}

// writeLandingStatus renders a minimal, mobile-friendly HTML confirmation
// page in loc's language.
func (h *Handler) writeLandingStatus(
	writer http.ResponseWriter, loc i18n.Locale, status int, title, body, pageURL string,
) error {
	writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	// An expired link's page is in the browser's language (landingLocale).
	writer.Header().Add("Vary", "Accept-Language")
	securityheaders.ApplyBaseline(writer.Header())
	writer.WriteHeader(status)

	link := ""
	if pageURL != "" {
		link = fmt.Sprintf(
			`<p><a href="%s" style="color:#2563eb;">%s</a></p>`,
			html.EscapeString(pageURL), html.EscapeString(loc.T("subscriber.landing.back")))
	}

	page := fmt.Sprintf(`<!DOCTYPE html><html lang="%s"><head><meta charset="utf-8">`+
		`<meta name="viewport" content="width=device-width, initial-scale=1.0"><title>%s</title></head>`+
		`<body style="font-family:-apple-system,Segoe UI,Roboto,Arial,sans-serif;background:#f5f6f8;`+
		`margin:0;padding:48px 16px;color:#2d3748;text-align:center;">`+
		`<div style="max-width:480px;margin:0 auto;background:#fff;border-radius:8px;padding:32px;">`+
		`<h1 style="font-size:22px;color:#1a1a2e;">%s</h1><p>%s</p>%s</div></body></html>`,
		loc.Lang(), html.EscapeString(title), html.EscapeString(title), html.EscapeString(body), link)

	_, err := writer.Write([]byte(page))

	return err
}

// --- Atom feed ---

// Feed handles GET /api/v1/status-pages/:org/:slug/feed.xml — a public Atom feed
// of the status-update timeline. No auth.
func (h *Handler) Feed(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	slug := httpx.Param(req, "slug")

	ctx := req.Context()

	org, err := h.dbService.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return h.writeFeedNotFound(writer)
	}

	page, err := h.dbService.GetStatusPageBySlug(ctx, org.UID, slug)
	if err != nil || page == nil {
		return h.writeFeedNotFound(writer)
	}

	// The feed is a read of the page, so it is gated like the page, by the
	// same single gate (statuspagekiosk.Decide): disabled or `private` is not
	// found unless the caller is a signed-in member of the org (spec
	// 2026-11-27-01) or holds the kiosk token. A feed reader that followed the
	// URL after unlocking in a browser carries the cookie; one that never
	// unlocked gets a 401 it can surface to its user.
	//
	// The unlock cookie is read off this very request, as the feed always
	// did, so the handler does not depend on the grant middleware being
	// mounted in front of it.
	switch statuspagekiosk.Decide(statuspagelock.WithGrant(ctx, statuspagelock.FromRequest(req)), page) {
	case statuspagekiosk.DecisionNotFound:
		return h.writeFeedNotFound(writer)
	case statuspagekiosk.DecisionLocked:
		statuspagecache.ApplyGated(writer.Header())

		return h.WriteError(writer, http.StatusUnauthorized,
			base.ErrorCodeStatusPageLocked, "This status page is password protected")
	case statuspagekiosk.DecisionAllow:
	}

	// Same bound as the page's own recentUpdates: a row written before the
	// write path validated history_days must not size the feed's window.
	historyDays := page.HistoryDays
	if historyDays <= 0 {
		historyDays = statuspages.MaxHistoryDays
	}

	historyDays = statuspages.ClampHistoryDays(historyDays)

	updates, err := h.dbService.ListPublicStatusUpdates(ctx, page.UID, historyDays)
	if err != nil {
		return h.WriteInternalError(writer, req, err)
	}

	feed := h.buildFeed(orgSlug, slug, page.Name, updates)

	return h.writeFeed(writer, feed, page.Visibility)
}

func (h *Handler) buildFeed(
	orgSlug, slug, pageName string, updates []*db.PublicStatusUpdate,
) *atomfeed.Feed {
	feedURL := fmt.Sprintf("%s/api/v1/status-pages/%s/%s/feed.xml", h.baseURL(), orgSlug, slug)
	pageURL := h.statusPageURL(orgSlug, slug)

	updated := time.Now().UTC().Format(time.RFC3339)
	if len(updates) > 0 {
		updated = updates[0].PublishedAt.UTC().Format(time.RFC3339)
	}

	feed := &atomfeed.Feed{
		Title:    pageName + " status updates",
		ID:       feedURL,
		Updated:  updated,
		Subtitle: "Status updates from " + pageName,
		Links: []atomfeed.Link{
			{Href: feedURL, Rel: "self"},
			{Href: pageURL, Rel: "alternate"},
		},
	}

	feed.Entries = make([]atomfeed.Entry, 0, len(updates))
	for _, upd := range updates {
		entryLink := pageURL
		if upd.LinkURL != nil && *upd.LinkURL != "" {
			entryLink = *upd.LinkURL
		}

		feed.Entries = append(feed.Entries, atomfeed.Entry{
			Title:     upd.Title,
			ID:        fmt.Sprintf("%s#%s", feedURL, upd.UID),
			Updated:   upd.PublishedAt.UTC().Format(time.RFC3339),
			Published: upd.PublishedAt.UTC().Format(time.RFC3339),
			Link:      atomfeed.Link{Href: entryLink},
			Content:   atomfeed.Text{Type: "text", Body: upd.BodyMarkdown},
		})
	}

	return feed
}

func (h *Handler) writeFeed(writer http.ResponseWriter, feed *atomfeed.Feed, visibility string) error {
	writer.Header().Set("Content-Type", atomfeed.ContentType)
	// The feed body carries the page's update titles and bodies verbatim, so a
	// password-gated page's feed must never be retained by a shared cache —
	// same rule, same helper as the page itself (spec 2026-08-22-06).
	statuspagecache.Apply(writer.Header(), visibility, statuspagecache.FeedMaxAge)
	writer.WriteHeader(http.StatusOK)

	return atomfeed.Encode(writer, feed)
}

func (h *Handler) writeFeedNotFound(writer http.ResponseWriter) error {
	statuspagecache.ApplyGated(writer.Header())

	return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeStatusPageNotFound, "Status page not found")
}

// freshLinkPath is the public endpoint the expired-link page posts to.
const freshLinkPath = "/api/v1/public/status-subscribers/unsubscribe/fresh-link"

// writeFreshLinkOffer renders the page of an expired unsubscribe link: it
// offers to send a fresh link to the subscriber's own address.
func (h *Handler) writeFreshLinkOffer(writer http.ResponseWriter, loc i18n.Locale, token string) error {
	writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	writer.Header().Add("Vary", "Accept-Language")
	securityheaders.ApplyBaseline(writer.Header())
	writer.WriteHeader(http.StatusGone)

	title := loc.T("subscriber.landing.linkExpired.title")

	page := fmt.Sprintf(`<!DOCTYPE html><html lang="%s"><head><meta charset="utf-8">`+
		`<meta name="viewport" content="width=device-width, initial-scale=1.0"><title>%s</title></head>`+
		`<body style="font-family:-apple-system,Segoe UI,Roboto,Arial,sans-serif;background:#f5f6f8;`+
		`margin:0;padding:48px 16px;color:#2d3748;text-align:center;">`+
		`<div style="max-width:480px;margin:0 auto;background:#fff;border-radius:8px;padding:32px;">`+
		`<h1 style="font-size:22px;color:#1a1a2e;">%s</h1><p>%s</p>`+
		`<form method="post" action="%s" data-testid="fresh-link-form">`+
		`<input type="hidden" name="token" value="%s">`+
		`<button type="submit" data-testid="fresh-link-button" style="background:#2563eb;color:#fff;`+
		`border:0;border-radius:6px;padding:10px 20px;font-weight:600;cursor:pointer;">%s</button>`+
		`</form></div></body></html>`,
		loc.Lang(), html.EscapeString(title), html.EscapeString(title),
		html.EscapeString(loc.T("subscriber.landing.linkExpired.body")),
		freshLinkPath, html.EscapeString(token),
		html.EscapeString(loc.T("subscriber.landing.linkExpired.button")))

	_, err := writer.Write([]byte(page))

	return err
}

// SendFreshLink handles POST /api/v1/public/status-subscribers/unsubscribe/fresh-link:
// it mails the subscriber of an expired unsubscribe link a fresh one, within the
// fresh-link budgets. The answer depends neither on the token nor on the
// budgets, so the endpoint reveals nothing about who is subscribed.
func (h *Handler) SendFreshLink(writer http.ResponseWriter, req *http.Request) error {
	token := req.FormValue("token")
	loc := h.landingLocale(req, h.tokenSubscriber(req.Context(), token, true))

	if err := h.svc.SendFreshUnsubscribeLink(req.Context(), token, h.clientIP(req)); err != nil &&
		!errors.Is(err, ErrInvalidToken) {
		h.logger.ErrorContext(req.Context(), "status subscriber fresh link failed", "error", err)
	}

	return h.writeLanding(writer, loc,
		loc.T("subscriber.landing.linkSent.title"), loc.T("subscriber.landing.linkSent.body"), "")
}
