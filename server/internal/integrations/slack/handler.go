package slack

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	mw "github.com/fclairamb/solidping/server/internal/middleware"
	"github.com/fclairamb/solidping/server/internal/oauthstate"
)

// GetDestinations returns the list of Slack channels and DM targets available
// for the given integration connection (identified by :uid within :org).
//
// Route: GET /api/v1/orgs/:org/channels/:uid/slack/destinations.
func (h *Handler) GetDestinations(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	channelUID := httpx.Param(req, "uid")

	resp, err := h.svc.GetDestinations(req.Context(), orgSlug, channelUID)
	if err != nil {
		switch {
		case errors.Is(err, ErrConnectionNotFound), errors.Is(err, ErrOrganizationNotFound):
			return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeIntegrationNotFound,
				"Channel not found")
		case errors.Is(err, ErrNotSlackChannel):
			return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError,
				"Channel is not of type slack")
		case errors.Is(err, ErrSlackNotConnected):
			return h.WriteError(writer, http.StatusConflict, base.ErrorCodeChannelNotConnected,
				"Slack channel is not connected — install the Slack app")
		default:
			// Wrap Slack API failures as 502 so callers can distinguish bot-token
			// issues from general server errors.
			return h.WriteError(writer, http.StatusBadGateway, base.ErrorCodeInternalError,
				"Could not connect to Slack workspace")
		}
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// Handler provides HTTP handlers for Slack integration endpoints.
type Handler struct {
	base.HandlerBase
	svc        *Service
	cfg        *config.Config
	supervisor *SlackSocketSupervisor

	// respond, when set, redirects sendMentionResponse away from posting via
	// chat.postMessage and hands the reply back to this func instead. Used
	// only by the /solidping slash-command adapter (solidping_command.go) to
	// reuse handleMentionCommand's router while answering ephemerally in the
	// synchronous HTTP response, rather than posting in-channel. A Handler
	// built via NewHandler (the real app_mention path) never sets this, so
	// that transport's behavior is unchanged.
	respond func(msg *MessageResponse) error

	// responseURLClient, when set, replaces responseURLHTTPClient for the
	// /solidping check follow-up. Tests inject a recording transport here.
	responseURLClient *http.Client

	// events tracks the Events API deliveries handled in the background, so
	// tests can wait for them.
	events sync.WaitGroup
}

// responseClient returns the client used to post to a response_url.
func (h *Handler) responseClient() *http.Client {
	if h.responseURLClient != nil {
		return h.responseURLClient
	}

	return responseURLHTTPClient
}

// NewHandler creates a new Slack handler.
func NewHandler(service *Service, cfg *config.Config) *Handler {
	return &Handler{
		HandlerBase: base.NewHandlerBase(cfg),
		svc:         service,
		cfg:         cfg,
	}
}

// SetSocketSupervisor attaches a running Socket Mode supervisor so the
// GetSocketStatus endpoint can surface its state. Optional — call only on
// nodes that actually run the supervisor.
func (h *Handler) SetSocketSupervisor(s *SlackSocketSupervisor) {
	h.supervisor = s
}

// GetSocketStatus returns the current Slack Socket Mode supervisor status.
//
// Route: GET /api/v1/integrations/slack/socket/status.
func (h *Handler) GetSocketStatus(writer http.ResponseWriter, _ *http.Request) error {
	if h.supervisor == nil {
		return h.WriteJSON(writer, http.StatusOK, SocketStatus{Enabled: false})
	}

	return h.WriteJSON(writer, http.StatusOK, h.supervisor.GetStatus())
}

// installErrorPage is where we send the user when an install fails. The
// page lives in the marketing site and renders a friendly explanation
// based on the `reason` query parameter.
const installErrorPage = "https://www.solidping.io/saas/install-error"

// Install is the public Marketplace direct-install entry point. It mints a
// fresh CSRF state and 302s to Slack. No auth required — Slack hits this
// URL with no session.
//
// It intentionally does NOT honor `org` or `channelUid` query params — this
// endpoint is unauthenticated, so trusting caller-supplied org/channel
// targeting here would let anyone auto-join themselves into an arbitrary org
// or overwrite an arbitrary channel's Slack credentials by completing OAuth
// with their own workspace (see spec 2026-07-05-01, "Security problem").
// Org-scoped installs must go through the authenticated
// POST /orgs/:org/integrations/slack/install-url endpoint instead
// (BuildInstallURLForOrg below), which takes the org from the session.
//
// GET /api/v1/integrations/slack/install[?source=marketplace].
func (h *Handler) Install(writer http.ResponseWriter, req *http.Request) error {
	source := req.URL.Query().Get("source")

	authorizeURL, err := h.svc.BuildInstallURL(req.Context(), source, "", "")
	if err != nil {
		slog.ErrorContext(req.Context(), "Failed to build Slack install URL", "error", err)
		h.redirectInstallError(writer, req, "unknown")

		return nil
	}

	http.Redirect(writer, req, authorizeURL, http.StatusFound)

	return nil
}

// installURLRequest is the optional JSON body for BuildInstallURLForOrg.
type installURLRequest struct {
	ChannelUID string `json:"channelUid"`
}

// installURLResponse is returned by BuildInstallURLForOrg.
type installURLResponse struct {
	URL string `json:"url"`
}

// BuildInstallURLForOrg mints a Slack OAuth authorization URL scoped to the
// authenticated caller's organization. Unlike Install, this endpoint sits
// behind the normal org-auth chain (RequireAuth + RequireOrgAccess), so the
// org comes from the verified route context — never from client input — and
// RequireOrgAccess already rejects non-members before this handler runs.
//
// POST /api/v1/orgs/:org/integrations/slack/install-url
// Body (optional): { "channelUid": "<uid>" }.
func (h *Handler) BuildInstallURLForOrg(writer http.ResponseWriter, req *http.Request) error {
	org, ok := mw.GetOrganizationFromContext(req.Context())
	if !ok || org == nil {
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeOrganizationNotFound,
			"Organization not found")
	}

	var body installURLRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: "body", Message: "Invalid JSON format"},
		})
	}

	// The installing member rides along in the state so the callback keeps
	// their session instead of resolving a user from the Slack email. A
	// service-authorized request carries no user and keeps the legacy flow.
	var installUserUID string
	if user, userOK := mw.GetUserFromContext(req.Context()); userOK && user != nil {
		installUserUID = user.UID
	}

	authorizeURL, binding, err := h.svc.BuildOrgInstallURL(
		req.Context(), org.UID, org.Slug, body.ChannelUID, installUserUID)
	if err != nil {
		if errors.Is(err, ErrConnectionNotFound) {
			return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeIntegrationNotFound,
				"Channel not found")
		}

		slog.ErrorContext(req.Context(), "Failed to build org-scoped Slack install URL", "error", err)

		return h.WriteInternalError(writer, req, err)
	}

	// Bind the member install to this browser (security finding BC5): the
	// callback completes it only when the same browser comes back with the
	// cookie, so the URL is useless to anyone it is forwarded to.
	if binding != "" {
		setInstallBindingCookie(writer, req, h.svc, binding)
	}

	return h.WriteJSON(writer, http.StatusOK, installURLResponse{URL: authorizeURL})
}

// setInstallBindingCookie stores a member install's browser binding, for as
// long as the install state lives, on the callback path only.
func setInstallBindingCookie(writer http.ResponseWriter, req *http.Request, svc *Service, binding string) {
	oauthstate.SetBindingCookie(writer, req, InstallBindingCookie,
		svc.InstallBindingCookiePath(), binding, installStateTTL)
}

// consumeInstallBinding returns the install binding cookie the browser sent
// ("" when none) and clears it: the binding is single-use like the state,
// whatever the outcome of the callback.
func (h *Handler) consumeInstallBinding(writer http.ResponseWriter, req *http.Request) string {
	binding := oauthstate.BindingFromRequest(req, InstallBindingCookie)
	if binding != "" {
		oauthstate.ClearBindingCookie(writer, req, InstallBindingCookie, h.svc.InstallBindingCookiePath())
	}

	return binding
}

// OAuthCallback handles the OAuth callback from Slack.
func (h *Handler) OAuthCallback(writer http.ResponseWriter, req *http.Request) error {
	code := req.URL.Query().Get("code")
	state := req.URL.Query().Get("state")
	errorParam := req.URL.Query().Get("error")

	binding := h.consumeInstallBinding(writer, req)

	if errorParam != "" {
		slog.WarnContext(req.Context(), "OAuth error from Slack", "error", errorParam)
		h.redirectInstallError(writer, req, "oauth_failed")

		return nil
	}

	if code == "" || state == "" {
		h.redirectInstallError(writer, req, "state_invalid")

		return nil
	}

	result, err := h.svc.HandleOAuthCallback(req.Context(), code, state, binding)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidState):
			slog.WarnContext(req.Context(), "Slack OAuth state rejected", "error", err)
			h.redirectInstallError(writer, req, "state_invalid")
		case errors.Is(err, ErrInstallNotAuthorized):
			slog.WarnContext(req.Context(), "Slack org-scoped install no longer authorized", "error", err)
			h.redirectInstallError(writer, req, "install_not_authorized")
		case errors.Is(err, ErrEmailRequired):
			slog.WarnContext(req.Context(), "Slack OAuth email missing", "error", err)
			h.redirectInstallError(writer, req, "email_missing")
		case errors.Is(err, ErrOAuthFailed):
			slog.ErrorContext(req.Context(), "Slack OAuth exchange failed", "error", err)
			h.redirectInstallError(writer, req, "oauth_failed")
		default:
			slog.ErrorContext(req.Context(), "Slack OAuth callback failed", "error", err)
			h.redirectInstallError(writer, req, "unknown")
		}

		return nil
	}

	// An install started by a member from the dashboard leaves the browser's
	// session alone: the member is still signed in, so land them on the
	// connection directly (spec 2026-11-30-02).
	if result.KeepSession {
		http.Redirect(writer, req, h.cfg.Server.BaseURL+landingPath(result), http.StatusFound)

		return nil
	}

	// Hand the session to the dashboard through a single-use code, like every
	// other federated login (spec 2026-09-25-12): the tokens never appear in
	// the redirect URL. When the org did not admit the installing user the
	// session is scoped to an org they already belong to (the dashboard lands
	// there) or, failing that, org-less (the dashboard lands on its
	// request-access surface) — never on the channel.
	if result.Pending {
		slog.InfoContext(req.Context(), "Slack install completed without org membership",
			"org_slug", result.OrgSlug, "user_uid", result.UserUID)
	}

	outcome := &auth.ProviderOutcome{
		AccessToken:     result.AccessToken,
		RefreshToken:    result.RefreshToken,
		ExpiresIn:       result.ExpiresIn,
		OrgSlug:         result.OrgSlug,
		UserUID:         result.UserUID,
		Pending:         result.Pending,
		FallbackOrgSlug: result.FallbackOrgSlug,
		PendingOrgSlug:  result.OrgSlug,
		Requires2FA:     result.Requires2FA,
		TempToken:       result.TempToken,
	}

	if err := auth.RedirectWithHandoff(writer, req, h.svc.db,
		h.cfg.Server.BaseURL, outcome, landingPath(result)); err != nil {
		slog.ErrorContext(req.Context(), "Failed to hand off the Slack install session", "error", err)
		h.redirectInstallError(writer, req, "unknown")
	}

	return nil
}

// redirectInstallError sends the user to the marketing site's friendly
// install-error page with a machine-readable reason code so the page can
// surface the right message and Try-Again link.
func (h *Handler) redirectInstallError(
	writer http.ResponseWriter, req *http.Request, reason string,
) {
	target := installErrorPage + "?reason=" + url.QueryEscape(reason)
	http.Redirect(writer, req, target, http.StatusFound)
}

// HandleEvents handles incoming Slack events.
func (h *Handler) HandleEvents(writer http.ResponseWriter, req *http.Request) error {
	var event Event
	if err := json.NewDecoder(req.Body).Decode(&event); err != nil {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError,
			"Invalid JSON payload")
	}

	// Handle URL verification challenge
	if event.Type == "url_verification" {
		return h.WriteJSON(writer, http.StatusOK, map[string]string{
			"challenge": event.Challenge,
		})
	}

	// Always return 200 to acknowledge receipt
	writer.WriteHeader(http.StatusOK)

	// Handle actual events after the acknowledgement, in the background: Slack
	// drops the connection when the 200 takes over 3 s, which cancels the
	// request context and every Slack API call (chat.unfurl…) made with it.
	if event.Type == "event_callback" {
		h.handleEventAsync(req.Context(), &event)
	}

	return nil
}

// eventHandlingTimeout bounds the background handling of one Events API
// delivery, now detached from the request context.
const eventHandlingTimeout = 30 * time.Second

// handleEventAsync handles an Events API delivery on a context detached from
// the request, bounded by eventHandlingTimeout. A failure is logged, never
// returned: Slack has already been acknowledged, so it does not retry.
func (h *Handler) handleEventAsync(reqCtx context.Context, event *Event) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(reqCtx), eventHandlingTimeout)

	h.events.Add(1)

	go func() {
		defer h.events.Done()
		defer cancel()

		if err := h.handleEvent(ctx, event); err != nil {
			level := slog.LevelError
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				// Our own timeout, not a Slack or SolidPing fault.
				level = slog.LevelWarn
			}

			slog.Log(ctx, level, "Failed to handle event",
				"event_type", event.Event.Type,
				"error", err,
			)
		}
	}()
}

// HandleCommand handles incoming slash commands.
func (h *Handler) HandleCommand(writer http.ResponseWriter, req *http.Request) error {
	if err := req.ParseForm(); err != nil {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError,
			"Invalid form data")
	}

	cmd := Command{
		Token:       req.FormValue("token"),
		TeamID:      req.FormValue("team_id"),
		TeamDomain:  req.FormValue("team_domain"),
		ChannelID:   req.FormValue("channel_id"),
		ChannelName: req.FormValue("channel_name"),
		UserID:      req.FormValue("user_id"),
		UserName:    req.FormValue("user_name"),
		Command:     req.FormValue("command"),
		Text:        req.FormValue("text"),
		ResponseURL: req.FormValue("response_url"),
		TriggerID:   req.FormValue("trigger_id"),
		APIAppID:    req.FormValue("api_app_id"),
		ThreadTS:    req.FormValue("thread_ts"),
	}

	response, err := h.handleCommand(req.Context(), &cmd)
	if err != nil {
		slog.ErrorContext(req.Context(), "Failed to handle command",
			"command", cmd.Command,
			"error", err,
		)

		// Return error message to user
		return h.WriteJSON(writer, http.StatusOK, &MessageResponse{
			ResponseType: ResponseTypeEphemeral,
			Text:         "Sorry, an error occurred while processing your command.",
		})
	}

	// If no response (posted via API), just acknowledge with empty 200
	if response == nil {
		writer.WriteHeader(http.StatusOK)

		return nil
	}

	return h.WriteJSON(writer, http.StatusOK, response)
}

// HandleInteraction handles incoming interactions (buttons, modals, shortcuts).
func (h *Handler) HandleInteraction(writer http.ResponseWriter, req *http.Request) error {
	if err := req.ParseForm(); err != nil {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError,
			"Invalid form data")
	}

	payloadStr := req.FormValue("payload")
	if payloadStr == "" {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError,
			"Missing payload")
	}

	var interaction Interaction
	if err := json.Unmarshal([]byte(payloadStr), &interaction); err != nil {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError,
			"Invalid payload JSON")
	}

	response, err := h.handleInteraction(req.Context(), &interaction)
	if err != nil {
		slog.ErrorContext(req.Context(), "Failed to handle interaction",
			"type", interaction.Type,
			"error", err,
		)

		// Return empty response for most errors
		writer.WriteHeader(http.StatusOK)

		return nil
	}

	if response != nil {
		return h.WriteJSON(writer, http.StatusOK, response)
	}

	writer.WriteHeader(http.StatusOK)

	return nil
}
