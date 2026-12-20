// Package events provides event listing HTTP handlers.
package events

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/middleware"
)

// Handler handles HTTP requests for events.
type Handler struct {
	base.HandlerBase
	svc *Service
}

// NewHandler creates a new events handler.
func NewHandler(service *Service, cfg *config.Config) *Handler {
	return &Handler{
		HandlerBase: base.NewHandlerBase(cfg),
		svc:         service,
	}
}

// ListEvents handles GET /api/v1/orgs/:org/events.
func (h *Handler) ListEvents(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")

	query := req.URL.Query()

	opts, err := parseFilters(req)
	if err != nil {
		return h.WriteErrorErr(
			writer, req, http.StatusBadRequest, base.ErrorCodeValidationError,
			"Invalid since/until parameter", err)
	}

	// Parse cursor
	if cursor := query.Get("cursor"); cursor != "" {
		opts.Cursor = cursor
	}

	// Parse limit (canonical) or size (deprecated alias). Default 20, max 100.
	limit, err := base.ParsePageLimit(query, opts.Size, 100)
	if err != nil {
		return h.WriteErrorErr(
			writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid limit parameter", err)
	}
	opts.Size = limit

	opts.Ascending, err = base.ParseOrder(query)
	if err != nil {
		return h.WriteErrorErr(
			writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid order parameter", err)
	}

	response, err := h.svc.ListEvents(req.Context(), orgSlug, &opts)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, response)
}

// parseFilters reads the Audit-page filters shared by the paged listing and the
// export, so the two cannot drift. Cursor, limit and order are the caller's.
func parseFilters(req *http.Request) (ListEventsOptions, error) {
	query := req.URL.Query()
	opts := ListEventsOptions{Size: 20, Caller: callerFrom(req)}

	// Parse eventType filter (comma-separated, exact match)
	if typeParam := query.Get("eventType"); typeParam != "" {
		opts.EventTypes = splitCSV(typeParam)
	}

	// Parse type filter (comma-separated FAMILY prefixes, e.g. ?type=auth,member).
	// Deliberately a separate parameter from eventType rather than an overload
	// of it: "auth" is not an event type, and silently prefix-matching an exact
	// filter would make `?eventType=check.created` also admit a future
	// `check.created_from_template`.
	if familyParam := query.Get("type"); familyParam != "" {
		opts.EventTypePrefixes = splitCSV(familyParam)
	}

	// Parse actorUserUid (spec name) / actorUid (alias). The COLUMN is
	// actor_uid; the spec calls the concept actor_user_uid. Both spellings are
	// accepted so neither name is a trap.
	if actorUID := firstNonEmpty(query.Get("actorUserUid"), query.Get("actorUid")); actorUID != "" {
		opts.ActorUID = &actorUID
	}

	// Target identity lives in the redacted payload (target_uid /
	// target_type), so these are payload predicates rather than column ones —
	// the target is polymorphic across checks, policies, tokens and members.
	if targetUID := query.Get("targetUid"); targetUID != "" {
		opts.TargetUID = &targetUID
	}

	if targetType := query.Get("targetType"); targetType != "" {
		opts.TargetType = &targetType
	}

	// `target` is the operator-facing free-text box: an exact UID or part of
	// the target's captured name. `targetUid` above stays exact, for API
	// consumers that already hold the identifier.
	if target := strings.TrimSpace(query.Get("target")); target != "" {
		opts.TargetSearch = &target
	}

	// Honored for org admins/owners only — the service drops it otherwise,
	// so the filter cannot be used as an oracle for a column the caller is not
	// allowed to read.
	if sourceIP := query.Get("sourceIp"); sourceIP != "" {
		opts.SourceIP = &sourceIP
	}

	since, until, err := parseTimeRange(query)
	if err != nil {
		return opts, err
	}

	opts.Since = since
	opts.Until = until

	// Parse checkUid filter
	if checkUID := query.Get("checkUid"); checkUID != "" {
		opts.CheckUID = &checkUID
	}

	// Parse incidentUid filter
	if incidentUID := query.Get("incidentUid"); incidentUID != "" {
		opts.IncidentUID = &incidentUID
	}

	return opts, nil
}

// exportFormat resolves the export format: the format parameter wins, then the
// Accept header. Anything else is an error.
func exportFormat(req *http.Request) (string, error) {
	switch format := req.URL.Query().Get("format"); format {
	case FormatCSV, FormatNDJSON:
		return format, nil
	case "":
		mediaType, _, _ := strings.Cut(req.Header.Get("Accept"), ";")

		switch strings.TrimSpace(mediaType) {
		case "text/csv":
			return FormatCSV, nil
		case "application/x-ndjson":
			return FormatNDJSON, nil
		}

		return "", errFormatRequired
	default:
		return "", errFormatInvalid
	}
}

var (
	errFormatRequired = errors.New("format is required: csv or ndjson")
	errFormatInvalid  = errors.New("format must be csv or ndjson")
	errSinceRequired  = errors.New("since is required")
	errWindowTooLong  = errors.New("the since..until window must not exceed 366 days")
)

// ExportEvents handles GET /api/v1/orgs/:org/events/export: the audit trail over
// a period as a streamed CSV or NDJSON attachment, oldest first.
func (h *Handler) ExportEvents(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")

	opts, err := parseFilters(req)
	if err != nil {
		return h.WriteErrorErr(
			writer, req, http.StatusBadRequest, base.ErrorCodeValidationError,
			"Invalid since/until parameter", err)
	}

	format, err := exportFormat(req)
	if err != nil {
		return h.WriteErrorErr(writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
	}

	if opts.Until == nil {
		now := time.Now().UTC()
		opts.Until = &now
	}

	switch {
	case opts.Since == nil:
		err = errSinceRequired
	case opts.Until.Sub(*opts.Since) > MaxExportWindow:
		err = errWindowTooLong
	}

	if err != nil {
		return h.WriteErrorErr(writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
	}

	var rows exportWriter

	wrote := false

	err = h.svc.ExportEvents(req.Context(), orgSlug, &ExportOptions{Filters: opts, Format: format},
		func() error {
			wrote = true

			var startErr error

			rows, startErr = beginExport(writer, orgSlug, format, &opts)

			return startErr
		},
		func(batch []EventResponse) error {
			if writeErr := rows.Write(batch); writeErr != nil {
				return writeErr
			}

			_ = http.NewResponseController(writer).Flush() // best effort: not every wrapper can flush

			return nil
		})
	if err == nil {
		return nil
	}

	if wrote {
		// Headers and rows are on the wire: a JSON error would corrupt the file.
		// Log it and cut the connection so the truncation is visible.
		slog.ErrorContext(req.Context(), "Audit log export aborted", "org", orgSlug, "error", err)

		panic(http.ErrAbortHandler)
	}

	return h.handleError(writer, req, err)
}

type exportWriter interface {
	Write(batch []EventResponse) error
}

// beginExport writes the attachment headers and returns the row writer.
func beginExport(
	writer http.ResponseWriter, orgSlug, format string, opts *ListEventsOptions,
) (exportWriter, error) {
	contentType := "text/csv; charset=utf-8"
	if format == FormatNDJSON {
		contentType = "application/x-ndjson"
	}

	writer.Header().Set("Content-Type", contentType)
	writer.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="audit-log-%s-%s-%s.%s"`,
		orgSlug, opts.Since.UTC().Format("20060102"), opts.Until.UTC().Format("20060102"), format))
	writer.WriteHeader(http.StatusOK)

	if format == FormatNDJSON {
		return NewNDJSONWriter(writer), nil
	}

	return NewCSVWriter(writer)
}

// ListIncidentEvents handles GET /api/v1/orgs/:org/incidents/:uid/events.
func (h *Handler) ListIncidentEvents(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	incidentUID := httpx.Param(req, "uid")

	query := req.URL.Query()

	// Parse query parameters
	opts := ListEventsOptions{
		IncidentUID: &incidentUID,
		Size:        20, // Default size
		Caller:      callerFrom(req),
	}

	// Parse cursor
	if cursor := query.Get("cursor"); cursor != "" {
		opts.Cursor = cursor
	}

	// Parse limit (canonical) or size (deprecated alias). Default 20, max 100.
	limit, err := base.ParsePageLimit(query, opts.Size, 100)
	if err != nil {
		return h.WriteErrorErr(
			writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid limit parameter", err)
	}
	opts.Size = limit

	opts.Ascending, err = base.ParseOrder(query)
	if err != nil {
		return h.WriteErrorErr(
			writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid order parameter", err)
	}

	response, err := h.svc.ListEvents(req.Context(), orgSlug, &opts)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, response)
}

// ListCheckEvents handles GET /api/v1/orgs/:org/checks/:checkUid/events.
func (h *Handler) ListCheckEvents(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	checkUID := httpx.Param(req, "checkUid")

	query := req.URL.Query()

	// Parse query parameters
	opts := ListEventsOptions{
		CheckUID: &checkUID,
		Size:     20, // Default size
		Caller:   callerFrom(req),
	}

	// Parse cursor
	if cursor := query.Get("cursor"); cursor != "" {
		opts.Cursor = cursor
	}

	// Parse limit (canonical) or size (deprecated alias). Default 20, max 100.
	limit, err := base.ParsePageLimit(query, opts.Size, 100)
	if err != nil {
		return h.WriteErrorErr(
			writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid limit parameter", err)
	}
	opts.Size = limit

	opts.Ascending, err = base.ParseOrder(query)
	if err != nil {
		return h.WriteErrorErr(
			writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid order parameter", err)
	}

	response, err := h.svc.ListEvents(req.Context(), orgSlug, &opts)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, response)
}

// handleError translates service errors to HTTP responses.
func (h *Handler) handleError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found")
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// callerFrom extracts the authenticated principal for the visibility gate. An
// unauthenticated request yields the zero Caller, which is treated as
// non-admin — these routes are behind RequireAuth, so that path is defensive
// rather than reachable.
func callerFrom(req *http.Request) Caller {
	user, ok := middleware.GetUserFromContext(req.Context())
	if !ok || user == nil {
		return Caller{}
	}

	return Caller{UserUID: user.UID, SuperAdmin: user.SuperAdmin}
}

// splitCSV splits a comma-separated parameter and drops empty entries, so
// "auth,,member" and a trailing comma do not produce a filter on "".
func splitCSV(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))

	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}

	return out
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}

	return ""
}

// parseTimeRange reads the since/until window. Both are RFC3339; either may be
// omitted. They were declared on the options struct and the filter from the
// start but never actually parsed, so a time-bounded audit query silently
// returned the whole trail.
func parseTimeRange(query map[string][]string) (*time.Time, *time.Time, error) {
	get := func(key string) string {
		if values, ok := query[key]; ok && len(values) > 0 {
			return values[0]
		}

		return ""
	}

	var since, until *time.Time

	if raw := get("since"); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return nil, nil, err
		}

		since = &parsed
	}

	if raw := get("until"); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return nil, nil, err
		}

		until = &parsed
	}

	return since, until, nil
}
