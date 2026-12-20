// Package incidents provides incident management HTTP handlers.
package incidents

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkfilter"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/middleware"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

// Handler handles HTTP requests for incidents.
type Handler struct {
	base.HandlerBase
	svc *Service
	// keys is captured at construction so the magic-link ack handler can verify
	// tokens without going through HandlerBase's unexported cfg field.
	keys signingkeys.Source
}

// NewHandler creates a new incidents handler.
func NewHandler(service *Service, cfg *config.Config) *Handler {
	return &Handler{
		HandlerBase: base.NewHandlerBase(cfg),
		svc:         service,
		keys:        cfg.Auth.LinkKeySource(),
	}
}

// ListIncidents handles GET /api/v1/orgs/:org/incidents.
func (h *Handler) ListIncidents(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")

	opts, parseErr := parseListIncidentsOptions(req.URL.Query())
	if parseErr != nil {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, parseErr.Error())
	}

	response, err := h.svc.ListIncidents(req.Context(), orgSlug, opts)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, response)
}

// Sentinel errors for query parsing. Capitalized strings are kept after
// translation in the handler so the API user-facing message reads naturally.
var (
	errInvalidSince = errors.New("invalid since: must be RFC3339")
	errInvalidUntil = errors.New("invalid until: must be RFC3339")
	errInvalidKind  = errors.New("invalid kind: must be one of check, degraded, slo_burn")
)

// parseIncidentKinds reads the comma-separated `kind` filter. Empty or absent
// means every kind (nil slice), which is the historical behavior; any value
// outside the models.IncidentKind* set is refused rather than silently
// matching nothing.
func parseIncidentKinds(raw string) ([]string, error) {
	if raw == "" {
		return nil, nil
	}

	parts := strings.Split(raw, ",")
	kinds := make([]string, 0, len(parts))

	for _, kind := range parts {
		switch kind {
		case models.IncidentKindCheck, models.IncidentKindDegraded, models.IncidentKindSLOBurn:
			kinds = append(kinds, kind)
		default:
			return nil, errInvalidKind
		}
	}

	return kinds, nil
}

// parseListIncidentsOptions extracts ListIncidents query parameters. Kept
// out of the handler so the handler stays under the cyclop limit.
func parseListIncidentsOptions(query url.Values) (*ListIncidentsOptions, error) {
	opts := &ListIncidentsOptions{Size: 20}

	checkUIDs, err := checkfilter.Split(query.Get("checkUid"))
	if err != nil {
		return nil, err
	}
	opts.CheckUIDs = checkUIDs

	if v := query.Get("checkGroupUid"); v != "" {
		opts.CheckGroupUID = v
	}

	if v := query.Get("memberCheckUid"); v != "" {
		opts.MemberCheckUID = v
	}

	if v := query.Get("state"); v != "" {
		opts.States = strings.Split(v, ",")
	}

	kinds, err := parseIncidentKinds(query.Get("kind"))
	if err != nil {
		return nil, err
	}
	opts.Kinds = kinds

	since, err := parseRFC3339(query.Get("since"))
	if err != nil {
		return nil, errInvalidSince
	}
	opts.Since = since

	until, err := parseRFC3339(query.Get("until"))
	if err != nil {
		return nil, errInvalidUntil
	}
	opts.Until = until

	if v := query.Get("cursor"); v != "" {
		opts.Cursor = v
	}

	limit, err := base.ParsePageLimit(query, opts.Size, 100)
	if err != nil {
		return nil, err
	}
	opts.Size = limit

	opts.Ascending, err = base.ParseOrder(query)
	if err != nil {
		return nil, err
	}

	applyListIncidentsExtras(query, opts)

	return opts, nil
}

// applyListIncidentsExtras handles the secondary query parameters (with,
// hideSuppressed, causedByIncidentUid). Split off so the parser stays under
// the cyclop limit.
func applyListIncidentsExtras(query url.Values, opts *ListIncidentsOptions) {
	if v := query.Get("with"); v != "" {
		for _, w := range strings.Split(v, ",") {
			switch w {
			case "check":
				opts.WithCheck = true
			case "members":
				opts.WithMembers = true
			}
		}
	}

	if v := query.Get("hideSuppressed"); v == "true" || v == "1" {
		opts.HideSuppressed = true
	}

	if v := query.Get("causedByIncidentUid"); v != "" {
		opts.CausedByUID = v
	}
}

// GetIncident handles GET /api/v1/orgs/:org/incidents/:uid.
func (h *Handler) GetIncident(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	incidentUID := httpx.Param(req, "uid")

	// Parse with parameter (e.g., ?with=check,members)
	opts := &GetIncidentOptions{}
	if withParam := req.URL.Query().Get("with"); withParam != "" {
		for _, w := range strings.Split(withParam, ",") {
			switch w {
			case "check":
				opts.WithCheck = true
			case "members":
				opts.WithMembers = true
			}
		}
	}

	response, err := h.svc.GetIncident(req.Context(), orgSlug, incidentUID, opts)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, response)
}

// parseRFC3339 parses an RFC3339 timestamp string, returning nil for empty strings.
func parseRFC3339(value string) (*time.Time, error) {
	if value == "" {
		return nil, nil //nolint:nilnil // nil,nil is intentional for absent params
	}

	parsedTime, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return nil, err
	}

	return &parsedTime, nil
}

// handleError translates service errors to HTTP responses.
func (h *Handler) handleError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found")
	case errors.Is(err, ErrIncidentNotFound):
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeNotFound, "Incident not found")
	case errors.Is(err, ErrSnoozeUntilInPast),
		errors.Is(err, ErrSnoozeTooLong),
		errors.Is(err, ErrSnoozeMissingDur),
		errors.Is(err, ErrSnoozeInvalidDur),
		errors.Is(err, ErrCommentEmpty),
		errors.Is(err, ErrCommentTooLong),
		errors.Is(err, ErrDeclareTitleRequired),
		errors.Is(err, ErrDeclareTitleTooLong),
		errors.Is(err, ErrDeclareDescriptionTooLong),
		errors.Is(err, ErrDeclareInvalidSeverity),
		errors.Is(err, ErrTooManyTargets),
		errors.Is(err, ErrTargetsNotDeclared),
		errors.Is(err, ErrPostmortemTooLong),
		errors.Is(err, ErrInvalidUpdateStatus):
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error())
	case errors.Is(err, ErrDeclareCheckNotFound), errors.Is(err, ErrDeclareGroupNotFound),
		errors.Is(err, ErrTargetNotFound):
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeNotFound, err.Error())
	case errors.Is(err, ErrTargetsIncidentResolved), errors.Is(err, ErrPostmortemNotResolved):
		return h.WriteError(writer, http.StatusConflict, base.ErrorCodeConflict, err.Error())
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

func (h *Handler) actorUID(req *http.Request) string {
	if user, ok := middleware.GetUserFromContext(req.Context()); ok && user != nil {
		return user.UID
	}

	return ""
}

// AcknowledgeIncidentByLink handles GET /api/v1/orgs/:org/incidents/:uid/ack?token=…
// — the magic-link path used from email notifications. Returns text/html so
// it renders nicely when opened from a mail client (the link is opened via a
// browser navigation, not a fetch call). Token verification both authenticates
// and identifies the recipient.
func (h *Handler) AcknowledgeIncidentByLink(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	incidentUID := httpx.Param(req, "uid")
	token := req.URL.Query().Get("token")

	if token == "" {
		writeAckPage(writer, h.ackPageLocale(req, ""), http.StatusBadRequest, ackHTMLMissingToken, orgSlug, incidentUID)

		return nil
	}

	payload, err := VerifyAckToken(req.Context(), h.keys, incidentUID, token)
	if err != nil {
		// An unverified token names no account: the browser picks the language.
		loc := h.ackPageLocale(req, "")

		switch {
		case errors.Is(err, ErrAckTokenExpired):
			writeAckPage(writer, loc, http.StatusGone, ackHTMLExpired, orgSlug, incidentUID)
		case errors.Is(err, ErrAckTokenSignature),
			errors.Is(err, ErrAckTokenIncidentMismatch),
			errors.Is(err, ErrAckTokenMalformed),
			errors.Is(err, ErrAckTokenPurposeMismatch):
			// PurposeMismatch covers a well-formed, correctly-signed token
			// presented here whose purpose isn't "ack" — e.g. an unsubscribe
			// token pasted into an ack URL. Same "invalid" bucket as a
			// tampered token: both are client errors, not server errors, and
			// telling them apart would leak which failure mode succeeded.
			writeAckPage(writer, loc, http.StatusBadRequest, ackHTMLInvalid, orgSlug, incidentUID)
		default:
			writeAckPage(writer, loc, http.StatusInternalServerError, ackHTMLError, orgSlug, incidentUID)
		}

		return nil
	}

	// Look up the user by email so the audit trail records a UID when
	// possible. Unknown emails are still allowed — the recipient_email goes
	// into the event payload either way.
	ackedBy := h.svc.lookupUserUIDByEmail(req.Context(), payload.RecipientEmail)

	// orgSlug/incidentUID are only safe to build a redirect URL from once we
	// reach this point: incidentUID was just verified against the token by
	// VerifyAckToken above, and tryEmailAck's DB ack below only succeeds if
	// this exact (orgSlug, incidentUID) pair resolves to a real incident —
	// so a mismatched org in the URL path fails the ack and falls into the
	// non-redirecting error page instead.
	loc := h.ackPageLocale(req, payload.RecipientEmail)
	if h.svc.tryEmailAck(req.Context(), orgSlug, incidentUID, ackedBy, payload.RecipientEmail) {
		writeAckPage(writer, loc, http.StatusOK, ackHTMLSuccess, orgSlug, incidentUID)
	} else {
		writeAckPage(writer, loc, http.StatusInternalServerError, ackHTMLError, orgSlug, incidentUID)
	}

	return nil
}

// AcknowledgeIncident handles POST /api/v1/orgs/:org/incidents/:uid/ack.
func (h *Handler) AcknowledgeIncident(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	incidentUID := httpx.Param(req, "uid")

	var body struct {
		Note string `json:"note"`
	}

	if req.Body != nil {
		_ = json.NewDecoder(req.Body).Decode(&body) // body is optional
	}

	incident, err := h.svc.AcknowledgeIncident(req.Context(), orgSlug, &AcknowledgeIncidentRequest{
		IncidentUID:    incidentUID,
		AcknowledgedBy: h.actorUID(req),
		Note:           body.Note,
		Via:            viaWeb,
	})
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK,
		h.svc.IncidentResponseWithAckActor(req.Context(), orgSlug, incident))
}

// UnacknowledgeIncident handles POST /api/v1/orgs/:org/incidents/:uid/unack.
func (h *Handler) UnacknowledgeIncident(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	incidentUID := httpx.Param(req, "uid")

	incident, err := h.svc.UnacknowledgeIncident(req.Context(), orgSlug, incidentUID, h.actorUID(req), viaWeb)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, incidentToResponse(incident))
}

// SnoozeIncident handles POST /api/v1/orgs/:org/incidents/:uid/snooze.
func (h *Handler) SnoozeIncident(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	incidentUID := httpx.Param(req, "uid")

	var body struct {
		Until    *time.Time `json:"until"`
		Duration string     `json:"duration"`
		Reason   string     `json:"reason"`
	}

	if req.Body != nil {
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid JSON body")
		}
	}

	snoozeReq := &SnoozeIncidentRequest{
		IncidentUID: incidentUID,
		ActorUID:    h.actorUID(req),
		Until:       body.Until,
		Reason:      body.Reason,
		Via:         viaWeb,
	}

	if body.Duration != "" {
		dur, err := time.ParseDuration(body.Duration)
		if err != nil {
			return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, ErrSnoozeInvalidDur.Error())
		}

		snoozeReq.Duration = &dur
	}

	incident, err := h.svc.SnoozeIncident(req.Context(), orgSlug, snoozeReq)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, incidentToResponse(incident))
}

// UnsnoozeIncident handles POST /api/v1/orgs/:org/incidents/:uid/unsnooze.
func (h *Handler) UnsnoozeIncident(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	incidentUID := httpx.Param(req, "uid")

	incident, err := h.svc.UnsnoozeIncident(req.Context(), orgSlug, incidentUID, h.actorUID(req), "manual")
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, incidentToResponse(incident))
}

// ResolveIncident handles POST /api/v1/orgs/:org/incidents/:uid/resolve.
func (h *Handler) ResolveIncident(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	incidentUID := httpx.Param(req, "uid")

	var body struct {
		Note string `json:"note"`
	}

	if req.Body != nil {
		_ = json.NewDecoder(req.Body).Decode(&body)
	}

	incident, err := h.svc.ResolveIncident(req.Context(), orgSlug, &ResolveIncidentRequest{
		IncidentUID: incidentUID,
		ActorUID:    h.actorUID(req),
		Note:        body.Note,
		Via:         viaWeb,
	})
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, incidentToResponse(incident))
}

// commentEventResponse mirrors the events-list DTO shape so the dashboard can
// reuse its Event type for the row returned by the create-comment endpoint.
type commentEventResponse struct {
	UID         string         `json:"uid"`
	IncidentUID *string        `json:"incidentUid,omitempty"`
	CheckUID    *string        `json:"checkUid,omitempty"`
	EventType   string         `json:"eventType"`
	ActorType   string         `json:"actorType"`
	ActorUID    *string        `json:"actorUid,omitempty"`
	Payload     map[string]any `json:"payload,omitempty"`
	CreatedAt   time.Time      `json:"createdAt"`
}

// AddComment handles POST /api/v1/orgs/:org/incidents/:uid/comments — an
// authenticated dashboard user appends a free-text comment to the incident
// timeline. Returns the created event so the client can render it optimistically.
func (h *Handler) AddComment(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	incidentUID := httpx.Param(req, "uid")

	var body struct {
		Text string `json:"text"`
	}

	if req.Body != nil {
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid JSON body")
		}
	}

	event, err := h.svc.AddComment(req.Context(), orgSlug, &AddCommentRequest{
		IncidentUID: incidentUID,
		Text:        body.Text,
		Source:      CommentSourceWeb,
		ActorUID:    h.actorUID(req),
	})
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusCreated, commentEventResponse{
		UID:         event.UID,
		IncidentUID: event.IncidentUID,
		CheckUID:    event.CheckUID,
		EventType:   string(event.EventType),
		ActorType:   string(event.ActorType),
		ActorUID:    event.ActorUID,
		Payload:     event.Payload,
		CreatedAt:   event.CreatedAt,
	})
}

// DeclareIncidentBody is the body of POST /api/v1/orgs/:org/incidents.
type DeclareIncidentBody struct {
	Title       string `json:"title"`
	Severity    string `json:"severity,omitempty"`
	Description string `json:"description,omitempty"`
	// Check and CheckGroup are optional UIDs or slugs, merged into Checks and
	// CheckGroups (spec 2026-12-07-01).
	Check       string   `json:"check,omitempty"`
	CheckGroup  string   `json:"checkGroup,omitempty"`
	Checks      []string `json:"checks,omitempty"`
	CheckGroups []string `json:"checkGroups,omitempty"`
}

// DeclareIncident handles POST /api/v1/orgs/:org/incidents — a human declares
// an incident no check failure produced (spec 2026-11-29-04).
func (h *Handler) DeclareIncident(writer http.ResponseWriter, req *http.Request) error {
	var body DeclareIncidentBody
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid JSON body")
	}

	incident, err := h.svc.DeclareIncident(req.Context(), httpx.Param(req, "org"), &DeclareIncidentRequest{
		Title:       body.Title,
		Severity:    body.Severity,
		Description: body.Description,
		Check:       body.Check,
		CheckGroup:  body.CheckGroup,
		Checks:      body.Checks,
		CheckGroups: body.CheckGroups,
		ActorUID:    h.actorUID(req),
		Via:         viaWeb,
	})
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusCreated, h.svc.IncidentResponseFor(req.Context(), incident))
}

// AddTargetsBody is the body of POST /api/v1/orgs/:org/incidents/:uid/targets.
type AddTargetsBody struct {
	Checks      []string `json:"checks,omitempty"`
	CheckGroups []string `json:"checkGroups,omitempty"`
}

// AddIncidentTargets handles POST /api/v1/orgs/:org/incidents/:uid/targets:
// adds checks and check groups to an open declared incident (spec
// 2026-12-07-01).
func (h *Handler) AddIncidentTargets(writer http.ResponseWriter, req *http.Request) error {
	var body AddTargetsBody
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid JSON body")
	}

	response, err := h.svc.AddIncidentTargets(req.Context(), httpx.Param(req, "org"), &ChangeTargetsRequest{
		IncidentUID: httpx.Param(req, "uid"),
		Checks:      body.Checks,
		CheckGroups: body.CheckGroups,
		ActorUID:    h.actorUID(req),
	})
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, response)
}

// RemoveIncidentTarget handles DELETE
// /api/v1/orgs/:org/incidents/:uid/targets/:targetUid.
func (h *Handler) RemoveIncidentTarget(writer http.ResponseWriter, req *http.Request) error {
	response, err := h.svc.RemoveIncidentTarget(req.Context(), httpx.Param(req, "org"),
		httpx.Param(req, "uid"), httpx.Param(req, "targetUid"), h.actorUID(req))
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, response)
}

// UpdatePostmortem handles PUT /api/v1/orgs/:org/incidents/:uid/postmortem.
func (h *Handler) UpdatePostmortem(writer http.ResponseWriter, req *http.Request) error {
	var body struct {
		Postmortem string `json:"postmortem"`
	}

	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid JSON body")
	}

	incident, err := h.svc.UpdatePostmortem(
		req.Context(), httpx.Param(req, "org"), httpx.Param(req, "uid"), h.actorUID(req), body.Postmortem)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	response := incidentToResponse(incident)
	response.Postmortem = incident.Postmortem

	return h.WriteJSON(writer, http.StatusOK, response)
}

// DraftPostmortem handles POST /api/v1/orgs/:org/incidents/:uid/postmortem/draft:
// drafts the post-mortem of a resolved incident from its timeline. 201 when a
// draft was written, 200 with the existing one untouched otherwise.
func (h *Handler) DraftPostmortem(writer http.ResponseWriter, req *http.Request) error {
	incident, created, err := h.svc.DraftPostmortem(
		req.Context(), httpx.Param(req, "org"), httpx.Param(req, "uid"), h.actorUID(req))
	if err != nil {
		return h.handleError(writer, req, err)
	}

	response := incidentToResponse(incident)
	response.Postmortem = incident.Postmortem

	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}

	return h.WriteJSON(writer, status, response)
}
