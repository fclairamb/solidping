// Package checks provides HTTP handlers for check management endpoints.
package checks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/fclairamb/solidping/server/internal/analytics"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/configregistry"
	"github.com/fclairamb/solidping/server/internal/checkers/urlparse"
	"github.com/fclairamb/solidping/server/internal/checkfilter"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	entcore "github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	entitlementshandler "github.com/fclairamb/solidping/server/internal/handlers/entitlements"
	"github.com/fclairamb/solidping/server/internal/httpx"
	mw "github.com/fclairamb/solidping/server/internal/middleware"
	"github.com/fclairamb/solidping/server/internal/regions"
	"github.com/fclairamb/solidping/server/internal/teamaccess"
)

// errInvalidStatus is returned when an unknown status token appears in ?status=.
var errInvalidStatus = errors.New("invalid status filter token")

// parseStatusFilter accepts a comma-separated list of status tokens
// (up/down/created/validating/degraded/warning/stale/disabled) and returns the
// matching CheckStatus values, plus whether `disabled` was asked for (it filters
// on `enabled`, not on the status column).
func parseStatusFilter(s string) ([]models.CheckStatus, bool, error) {
	parts := strings.Split(s, ",")
	out := make([]models.CheckStatus, 0, len(parts))
	disabled := false

	for _, raw := range parts {
		token := strings.TrimSpace(strings.ToLower(raw))
		switch token {
		case "":
			continue
		case "disabled":
			disabled = true
		case "created":
			out = append(out, models.CheckStatusCreated)
		case "up":
			out = append(out, models.CheckStatusUp)
		case "down":
			out = append(out, models.CheckStatusDown)
		case "validating":
			out = append(out, models.CheckStatusValidating)
		case "degraded":
			out = append(out, models.CheckStatusDegraded)
		case "warning":
			out = append(out, models.CheckStatusWarning)
		case models.WireStatusStale:
			out = append(out, models.CheckStatusStale)
		default:
			return nil, false, fmt.Errorf("%w: %s", errInvalidStatus, token)
		}
	}

	return out, disabled, nil
}

const (
	fieldType          = "type"
	fieldSlug          = "slug"
	fieldBody          = "body"
	fieldInternal      = "internal"
	msgInvalidJSON     = "Invalid JSON format"
	msgSlugConflictOrg = "A check with this slug already exists in this organization"
	// msgInternalNotWritable explains the refusal of a client-supplied
	// `internal` (spec 2026-08-27-01) — read-only, server-owned.
	msgInternalNotWritable = "The internal flag is read-only: it marks server-created checks and cannot be set by a client"
	// msgUnreadableBody is the field message for a request body that could not
	// be read off the wire at all.
	msgUnreadableBody = "could not read request body"
	// queryTrue is the literal a boolean query flag must equal to be enabled
	// (e.g. ?dryRun=true).
	queryTrue = "true"
	// msgPlanRequiresAdmin explains the refusal of `?plan=true` to a
	// non-admin: validating a document is member-level, but planning it reads
	// the organization's whole check set.
	msgPlanRequiresAdmin = "Admin access required to compute the reconcile plan (drop ?plan=true to validate only)"
)

// Handler provides HTTP handlers for check management endpoints.
type Handler struct {
	base.HandlerBase
	svc *Service
}

// NewHandler creates a new checks handler.
func NewHandler(service *Service, cfg *config.Config) *Handler {
	return &Handler{
		HandlerBase: base.NewHandlerBase(cfg),
		svc:         service,
	}
}

// ValidateCheck handles POST /api/v1/orgs/:org/checks/validate. It is
// CONTENT-NEGOTIATED (spec 2026-09-11-04): a body carrying a top-level
// `checks` list — JSON or YAML — is a whole export/manifest document and takes
// the document path; anything else is a single check definition and behaves
// exactly as before.
//
// Authorization is split rather than uniform, which is the point of the change:
//
//   - The DOCUMENT path is member-level. Validating a file writes nothing, and
//     a CI job that only wants "is this valid?" must not need a write-capable
//     token — needing one is why third parties kept maintaining their own
//     validators, which then drifted from the server by construction.
//   - The SINGLE-CHECK path keeps the write floor, enforced INLINE here
//     because the route itself no longer carries RequireOrgWrite. It answers
//     with middleware.ViewerWriteMessage verbatim, so the route-table proof in
//     internal/app still recognizes the floor.
//   - `?plan=true` needs admin: the plan reads the org's whole check set.
func (h *Handler) ValidateCheck(
	writer http.ResponseWriter, req *http.Request,
) error {
	orgSlug := httpx.Param(req, "org")

	body, readErr := io.ReadAll(req.Body)
	if readErr != nil {
		return h.WriteValidationError(writer, "Invalid body", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgUnreadableBody},
		})
	}

	if IsDocumentBody(body) {
		return h.validateDocument(writer, req, orgSlug, body)
	}

	if !h.orgRoleAtLeast(req, models.MemberRoleUser) {
		return h.WriteError(writer, http.StatusForbidden, base.ErrorCodeForbidden, mw.ViewerWriteMessage)
	}

	var validateReq ValidateCheckRequest
	if decodeErr := json.Unmarshal(body, &validateReq); decodeErr != nil {
		return h.WriteValidationError(
			writer, "Invalid JSON", []base.ValidationErrorField{
				{Name: fieldBody, Message: msgInvalidJSON},
			})
	}

	resp, err := h.svc.ValidateCheck(req.Context(), orgSlug, &validateReq)
	if err != nil {
		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// validateDocument answers the whole-document form of /checks/validate.
func (h *Handler) validateDocument(
	writer http.ResponseWriter, req *http.Request, orgSlug string, body []byte,
) error {
	doc, err := ParseManifest(body, req.Header.Get("Content-Type"))
	if err != nil {
		return h.WriteValidationError(writer, "Invalid document", []base.ValidationErrorField{
			{Name: fieldBody, Message: err.Error()},
		})
	}

	withPlan := req.URL.Query().Get("plan") == queryTrue
	if withPlan && !h.orgRoleAtLeast(req, models.MemberRoleAdmin) {
		return h.WriteError(writer, http.StatusForbidden, base.ErrorCodeForbidden, msgPlanRequiresAdmin)
	}

	resp, err := h.svc.ValidateDocumentForOrg(h.discoveryCtx(req.Context(), req), orgSlug, doc, withPlan)
	if err != nil {
		if errors.Is(err, ErrOrganizationNotFound) {
			return h.WriteErrorErr(
				writer, req, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
		}

		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// orgRoleAtLeast reports whether the authenticated caller holds at least
// minRole in the request's organization — the same hierarchical, membership-row
// test AuthMiddleware.requireOrgRole makes, done inline for the one route that
// carries two different floors on two different bodies. Reading the MEMBERSHIP
// ROW rather than claims.Role is what makes a demotion take effect on the next
// request instead of the next token refresh.
//
// The no-user case is where it deliberately does NOT behave like a single
// middleware, because the middlewares themselves do not agree there. A trusted
// service request resolves no user and has no membership row: RequireOrgWrite
// lets it past (`isServiceAuthorized`), while RequireOrgAdmin has no such
// bypass and refuses. This mirrors that split per floor rather than picking
// one — a service credential keeps the write-level access it already has on
// every other org route, and does not gain an admin-only surface (`?plan=true`)
// that RequireOrgAdmin would refuse it.
func (h *Handler) orgRoleAtLeast(req *http.Request, minRole models.MemberRole) bool {
	ctx := req.Context()

	user, ok := mw.GetUserFromContext(ctx)
	if !ok {
		return !minRole.AtLeast(models.MemberRoleAdmin)
	}

	if user.SuperAdmin {
		return true
	}

	org, ok := mw.GetOrganizationFromContext(ctx)
	if !ok {
		return false
	}

	member, err := h.svc.db.GetMemberByUserAndOrg(ctx, user.UID, org.UID)
	if err != nil || member == nil {
		return false
	}

	return member.Role.AtLeast(minRole)
}

// parseTypeFilter splits the `type` query parameter — singular name,
// comma-separated multi-value, per the API convention (`?type=ssh` /
// `?type=http,tcp`) — into the list of check types to filter on. Blank entries
// are dropped, so `?type=` and `?type=http,,tcp` both behave sensibly.
// More than checkfilter.MaxTypes raw entries is refused.
func parseTypeFilter(typeParam string) ([]string, error) {
	entries, err := checkfilter.SplitTypes(typeParam)
	if err != nil {
		return nil, err
	}

	var types []string

	for _, checkType := range entries {
		if trimmed := strings.TrimSpace(checkType); trimmed != "" {
			types = append(types, trimmed)
		}
	}

	return types, nil
}

// ParseStatusFilter is parseStatusFilter for other list endpoints that take the
// same `status` parameter (label suggestions).
func ParseStatusFilter(statusParam string) ([]models.CheckStatus, bool, error) {
	return parseStatusFilter(statusParam)
}

// ParseTypeFilter is parseTypeFilter for other list endpoints that take the
// same `type` parameter (label suggestions).
func ParseTypeFilter(typeParam string) ([]string, error) {
	return parseTypeFilter(typeParam)
}

// ParseLabelsFilter parses the `labels` parameter (key1:value1,key2:value2).
// Entries without a colon are ignored; nil when the parameter is empty. More
// than checkfilter.MaxLabelPairs raw entries is refused: each pair costs one
// subquery in the checks filter.
func ParseLabelsFilter(labelsParam string) (map[string]string, error) {
	pairs, err := checkfilter.SplitLabelPairs(labelsParam)
	if err != nil || pairs == nil {
		return nil, err
	}

	out := make(map[string]string, len(pairs))

	for _, pair := range pairs {
		kv := strings.SplitN(pair, ":", 2)
		if len(kv) == 2 {
			out[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
		}
	}

	return out, nil
}

// ParseCheckFilter parses the list filters GET /checks and GET /checks/stats
// share (spec 2026-12-18-12): `q`, `status`, `type`, `checkGroupUid` and
// `labels`. An unknown status token, too many types or too many label pairs is
// an error the handlers answer with a 400.
func ParseCheckFilter(query url.Values) (CheckFilter, error) {
	var filter CheckFilter

	labels, err := ParseLabelsFilter(query.Get("labels"))
	if err != nil {
		return CheckFilter{}, err
	}

	filter.Labels = labels

	if checkGroupUID := query.Get("checkGroupUid"); checkGroupUID != "" {
		filter.CheckGroupUID = &checkGroupUID
	}

	filter.Query = strings.Join(checkfilter.SearchTerms(query.Get("q")), " ")

	filter.Types, err = parseTypeFilter(query.Get(fieldType))
	if err != nil {
		return CheckFilter{}, err
	}

	if statusParam := query.Get("status"); statusParam != "" {
		filter.Statuses, filter.StatusDisabled, err = parseStatusFilter(statusParam)
		if err != nil {
			return CheckFilter{}, err
		}
	}

	return filter, nil
}

// GetCheckStats handles GET /api/v1/orgs/{org}/checks/stats: the org-wide
// aggregate check counters (spec 2026-08-02-06, GitHub issue #172).
//
// This endpoint exists because the dashboard used to derive its KPI counters
// from one page of the checks list, which the list endpoint clamps to 100
// rows — so every counter was silently wrong for orgs with more checks than
// that. The counts here come from a single SQL GROUP BY over the whole table.
//
// The counters are served from a per-org in-memory cache with a
// defaultCheckStatsTTL (1 minute) lifetime, so it can lag a check
// create/delete/status flip by up to that long. That is deliberate: these are
// informational counters on a polling dashboard, and the alternative — busting
// the cache from every check write path and from the result pipeline's status
// transitions — buys nothing at this staleness budget. Consumers needing an
// exact, immediately-consistent count must use the list endpoint's
// pagination.total instead.
//
// `?with=counts,availability` narrows the response to the listed parts
// (fclairamb/solidping-business#140): the availability part scans the org's
// trailing 30 days of results and can take seconds on a cold cache, so the
// dashboard fetches the counters on their own and renders them first. Without
// `with` the response carries every field, as it always did. The availability
// part is cached for defaultAvailabilityStatsTTL (5 minutes).
//
// The list filters of GET /checks (`q`, `status`, `type`, `checkGroupUid`,
// `labels`, parsed by ParseCheckFilter) narrow both parts to the checks the
// list returns for them (spec 2026-12-18-12). Without them the response is
// the org-wide one, from the same caches as before.
//
// Route ordering note: this MUST stay registered ahead of
// GET /orgs/:org/checks/:checkUid, or "stats" is captured as a check UID.
func (h *Handler) GetCheckStats(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")

	parts, err := ParseCheckStatsWith(req.URL.Query().Get("with"))
	if err != nil {
		return h.WriteValidationError(writer, "Invalid with parameter", []base.ValidationErrorField{
			{Name: "with", Message: "Allowed values: counts, availability"},
		})
	}

	filter, err := ParseCheckFilter(req.URL.Query())
	if err != nil {
		return h.WriteErrorErr(writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
	}

	stats, err := h.svc.GetCheckStatsParts(req.Context(), orgSlug, parts, &filter)
	if err != nil {
		return h.handleListError(writer, req, err)
	}

	if parts == AllCheckStatsParts() {
		return h.WriteJSON(writer, http.StatusOK, stats)
	}

	body, err := checkStatsPartBody(&stats, parts)
	if err != nil {
		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, body)
}

// checkStatsPartBody keeps only the JSON keys of the requested part, so a
// narrowed response never carries a zero or null that reads like real data.
func checkStatsPartBody(stats *CheckStatsResponse, parts CheckStatsParts) (map[string]json.RawMessage, error) {
	raw, err := json.Marshal(stats)
	if err != nil {
		return nil, err
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}

	for key := range fields {
		keep := parts.Counts
		if isAvailabilityStatsKey(key) {
			keep = parts.Availability
		}

		if !keep {
			delete(fields, key)
		}
	}

	return fields, nil
}

// ListChecks handles listing all checks for an organization.
//
//nolint:funlen,cyclop // List handler has many query parameter extractions
func (h *Handler) ListChecks(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	query := req.URL.Query()

	// Parse the "with" query parameter
	opts := ListChecksOptions{}
	withParam := query.Get("with")
	if withParam != "" {
		// Split by comma to handle multiple values
		parts := strings.Split(withParam, ",")
		for _, part := range parts {
			trimmed := strings.TrimSpace(part)
			switch trimmed {
			case "last_result":
				opts.IncludeLastResult = true
			case "last_status_change":
				opts.IncludeLastStatusChange = true
			case "discovery":
				opts.IncludeDiscovery = true
			}
		}
	}

	// The filters GET /checks/stats shares: q, status, type, checkGroupUid
	// and labels (format: key1:value1,key2:value2).
	filter, filterErr := ParseCheckFilter(query)
	if filterErr != nil {
		return h.WriteErrorErr(
			writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, filterErr.Error(), filterErr)
	}

	opts.Labels = filter.Labels
	opts.CheckGroupUID = filter.CheckGroupUID
	opts.Query = filter.Query
	opts.Types = filter.Types
	opts.Statuses = filter.Statuses
	opts.StatusDisabled = filter.StatusDisabled

	// Parse cursor
	opts.Cursor = query.Get("cursor")

	// Parse limit (default 20, max 100)
	opts.Limit = 20
	if limitParam := query.Get("limit"); limitParam != "" {
		limit, err := strconv.Atoi(limitParam)
		if err != nil {
			return h.WriteErrorErr(
				writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid limit parameter", err)
		}
		if limit < 1 {
			return h.WriteError(
				writer, http.StatusBadRequest, base.ErrorCodeValidationError, "Limit must be at least 1")
		}
		if limit > 100 {
			limit = 100
		}
		opts.Limit = limit
	}

	// Parse internal filter
	if internalParam := query.Get("internal"); internalParam != "" {
		opts.Internal = &internalParam
	}

	// The first-boot sample filter (spec 2026-12-16-21) and the template
	// filter (spec 2026-12-17-30).
	sample, sampleErr := parseOptionalBoolFilter(query.Get("sample"))
	template, templateErr := parseOptionalBoolFilter(query.Get("template"))
	// The checks gone from the source that listed them (spec 2026-12-19-03).
	gone, goneErr := parseGoneFromSource(query.Get("goneFromSource"))

	if filterErr := errors.Join(sampleErr, templateErr, goneErr); filterErr != nil {
		return h.WriteErrorErr(
			writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, filterErr.Error(), filterErr)
	}

	opts.Sample, opts.Template = sample, template
	opts.GoneFromSource = gone

	// Parse sort ordering (opt-in). "group", "targetHost" and "attention" are
	// recognized; any other non-empty value is a validation error rather than
	// a silently-ignored no-op. Empty/absent keeps the default created_at DESC
	// ordering.
	if sortParam := query.Get("sort"); sortParam != "" {
		if sortParam != "group" && sortParam != "targetHost" && sortParam != sortAttention {
			return h.WriteError(
				writer, http.StatusBadRequest, base.ErrorCodeValidationError,
				"Invalid sort parameter: only \"group\", \"targetHost\" or \"attention\" is supported")
		}
		opts.Sort = sortParam
	}

	response, err := h.svc.ListChecks(req.Context(), orgSlug, opts)
	if err != nil {
		return h.handleListError(writer, req, err)
	}

	for i := range response.Data {
		setCanEdit(req.Context(), &response.Data[i])
	}

	return h.WriteJSON(writer, http.StatusOK, response)
}

// teamForbiddenMessage answers a member whose teams give them edit rights, but
// not on this check (spec 2026-12-08-03).
const teamForbiddenMessage = "Your teams do not give you the edit right on this check. " +
	"A team edits the checks of the groups it is linked to and of their sub-groups; " +
	"a check outside them needs the user role."

// discoveryCtx marks the request context with whether the caller may change
// the discovery settings of a check: the admin role (spec 2026-12-19-02).
func (h *Handler) discoveryCtx(ctx context.Context, req *http.Request) context.Context {
	return WithDiscoveryEditor(ctx, h.orgRoleAtLeast(req, models.MemberRoleAdmin))
}

// setCanEdit fills canEdit on a check answered to the caller (spec
// 2026-12-08-03).
func setCanEdit(ctx context.Context, check *CheckResponse) {
	canEdit := teamaccess.FromContext(ctx).CanEditIn(check.CheckGroupUID)
	check.CanEdit = &canEdit
}

// CreateCheck handles creating a new check for an organization.
func (h *Handler) CreateCheck(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")

	var createReq CreateCheckRequest
	if err := json.NewDecoder(req.Body).Decode(&createReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	// Validate config is required
	if createReq.Config == nil {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: "config", Message: "Config is required"},
		})
	}

	// Infer type from URL if not specified
	if createReq.Type == "" {
		inferredType := configregistry.InferCheckTypeFromConfig(createReq.Config)
		if inferredType == "" {
			return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
				{Name: fieldType, Message: "Type is required when url is not provided or has unrecognized scheme"},
			})
		}

		createReq.Type = string(inferredType)
	}

	// Auto-generate name from URL if not provided
	// Slug auto-generation is handled by the service layer (via checker.Validate + sanitizeSlug)
	// to avoid the handler-generated slug being treated as user-provided.
	if createReq.Name == "" {
		if urlStr, ok := createReq.Config["url"].(string); ok && urlStr != "" {
			parsed, err := urlparse.Parse(urlStr)
			if err == nil {
				name, _ := parsed.SuggestNameSlug()
				createReq.Name = name
			}
		} else if domain, ok := createReq.Config["domain"].(string); ok && domain != "" {
			// For domain checks that don't use URL-based creation
			createReq.Name = "Domain: " + domain
		}
	}

	check, err := h.svc.CreateCheck(h.discoveryCtx(req.Context(), req), orgSlug, createReq)
	if err != nil {
		return h.handleCreateError(writer, req, err)
	}

	// Product analytics (spec 2026-08-02-08). No-op unless PostHog is
	// configured. Only the check TYPE is sent — never the target host, URL,
	// name, slug or any other part of the check configuration.
	captureCheckCreated(req, createReq.Type)
	setCanEdit(req.Context(), &check)

	return h.WriteJSON(writer, http.StatusCreated, check)
}

// captureCheckCreated records the check_created product event. Pseudonymous by
// construction: org UID + user UID only, plus the low-cardinality check type.
func captureCheckCreated(req *http.Request, checkType string) {
	var orgUID, userUID string
	if org, ok := mw.GetOrganizationFromContext(req.Context()); ok && org != nil {
		orgUID = org.UID
	}

	if claims, ok := mw.GetClaimsFromContext(req.Context()); ok && claims != nil {
		userUID = claims.UserUID
	}

	analytics.Capture(req.Context(), analytics.Event{
		Name:       analytics.EventCheckCreated,
		OrgUID:     orgUID,
		UserUID:    userUID,
		Properties: map[string]any{"checkType": checkType},
	})
}

// GetCheck handles retrieving a single check by UID or slug.
func (h *Handler) GetCheck(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	identifier := httpx.Param(req, "checkUid")

	// Parse the "with" query parameter. The discovery object of a promoted
	// check is always on this route (spec 2026-12-19-03).
	opts := GetCheckOptions{IncludeDiscovery: true}
	withParam := req.URL.Query().Get("with")
	if withParam != "" {
		parts := strings.Split(withParam, ",")
		for _, part := range parts {
			trimmed := strings.TrimSpace(part)
			switch trimmed {
			case "last_result":
				opts.IncludeLastResult = true
			case "last_status_change":
				opts.IncludeLastStatusChange = true
			case "region_freshness":
				opts.IncludeRegionFreshness = true
			}
		}
	}

	check, err := h.svc.GetCheck(req.Context(), orgSlug, identifier, opts)
	if err != nil {
		return h.handleGetError(writer, req, err)
	}

	setCanEdit(req.Context(), &check)

	return h.WriteJSON(writer, http.StatusOK, check)
}

// UpdateCheck handles updating an existing check by UID or slug.
func (h *Handler) UpdateCheck(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	identifier := httpx.Param(req, "checkUid")

	var updateReq UpdateCheckRequest
	if err := json.NewDecoder(req.Body).Decode(&updateReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	check, err := h.svc.UpdateCheck(h.discoveryCtx(req.Context(), req), orgSlug, identifier, &updateReq)
	if err != nil {
		return h.handleUpdateError(writer, req, err)
	}

	setCanEdit(req.Context(), &check)

	return h.WriteJSON(writer, http.StatusOK, check)
}

// RotateHeartbeatToken handles regenerating the ping token of a heartbeat
// check. Every previously issued ping URL stops working immediately (see
// Service.RotateHeartbeatToken for why there's no grace period). 400 for
// non-heartbeat checks, 404 for unknown checks.
func (h *Handler) RotateHeartbeatToken(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	identifier := httpx.Param(req, "checkUid")

	check, err := h.svc.RotateHeartbeatToken(req.Context(), orgSlug, identifier)
	if err != nil {
		return h.handleRotateHeartbeatTokenError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, check)
}

// handleRotateHeartbeatTokenError handles errors from RotateHeartbeatToken.
func (h *Handler) handleRotateHeartbeatTokenError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	case errors.Is(err, ErrCheckNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeCheckNotFound, "Check not found", err)
	case errors.Is(err, ErrNotHeartbeatCheck):
		return h.WriteErrorErr(
			writer, request, http.StatusBadRequest, base.ErrorCodeValidationError, "Check is not a heartbeat check", err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// UpsertCheck handles creating or updating a check by slug (idempotent operation).
func (h *Handler) UpsertCheck(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	slug := httpx.Param(req, "slug")

	var upsertReq UpsertCheckRequest
	if err := json.NewDecoder(req.Body).Decode(&upsertReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	// Validate config is required
	if upsertReq.Config == nil {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: "config", Message: "Config is required"},
		})
	}

	// Infer type from URL if not specified
	if upsertReq.Type == "" {
		inferredType := configregistry.InferCheckTypeFromConfig(upsertReq.Config)
		if inferredType == "" {
			return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
				{Name: fieldType, Message: "Type is required when url is not provided or has unrecognized scheme"},
			})
		}

		upsertReq.Type = string(inferredType)
	}

	// Auto-generate name from URL if not provided
	if upsertReq.Name == "" {
		if urlStr, ok := upsertReq.Config["url"].(string); ok && urlStr != "" {
			parsed, err := urlparse.Parse(urlStr)
			if err == nil {
				name, _ := parsed.SuggestNameSlug()
				upsertReq.Name = name
			}
		} else if domain, ok := upsertReq.Config["domain"].(string); ok && domain != "" {
			// For domain checks that don't use URL-based creation
			upsertReq.Name = "Domain: " + domain
		}
	}

	check, created, err := h.svc.UpsertCheck(h.discoveryCtx(req.Context(), req), orgSlug, slug, &upsertReq)
	if err != nil {
		return h.handleUpsertError(writer, req, err)
	}

	if created {
		return h.WriteJSON(writer, http.StatusCreated, check)
	}

	return h.WriteJSON(writer, http.StatusOK, check)
}

// DeleteCheck handles deleting a check by UID or slug.
func (h *Handler) DeleteCheck(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	identifier := httpx.Param(req, "checkUid")

	if err := h.svc.DeleteCheck(req.Context(), orgSlug, identifier); err != nil {
		return h.handleDeleteError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusNoContent, nil)
}

// CloneCheck handles POST /api/v1/orgs/:org/checks/:checkUid/clone.
// Empty body is valid; defaults produce an enabled clone with `(copy)` /
// `-copy` suffixes on name/slug.
func (h *Handler) CloneCheck(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	identifier := httpx.Param(req, "checkUid")

	var cloneReq CloneCheckRequest
	if err := json.NewDecoder(req.Body).Decode(&cloneReq); err != nil && !errors.Is(err, io.EOF) {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	check, err := h.svc.CloneCheck(h.discoveryCtx(req.Context(), req), orgSlug, identifier, &cloneReq)
	if err != nil {
		return h.handleCloneError(writer, req, err)
	}

	setCanEdit(req.Context(), &check)

	return h.WriteJSON(writer, http.StatusCreated, check)
}

// autoPlacementSunset is when POST /checks/auto-placement goes away, replaced
// by the bulk PATCH /checks with {"placement": "auto"} (spec 2026-11-05-01).
const autoPlacementSunset = "Tue, 15 Dec 2026 00:00:00 GMT"

// SwitchToAutoPlacement handles POST /api/v1/orgs/:org/checks/auto-placement,
// the checks list's bulk "Switch to automatic placement" (spec 2026-09-25-06).
// Superseded by BulkUpdateChecks with {"placement": "auto"} and removed after
// autoPlacementSunset: the response carries the Deprecation (RFC 9745) and
// Sunset (RFC 8594) headers.
func (h *Handler) SwitchToAutoPlacement(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")

	writer.Header().Set("Deprecation", "@1793836800") // 2026-11-05
	writer.Header().Set("Sunset", autoPlacementSunset)

	req.Body = http.MaxBytesReader(writer, req.Body, MaxBulkRequestBytes)

	var body AutoPlacementRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	resp, err := h.svc.SwitchToAutoPlacement(req.Context(), orgSlug, &body)
	if err != nil {
		if errors.Is(err, ErrOrganizationNotFound) {
			return h.WriteErrorErr(
				writer, req, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
		}

		if errors.Is(err, errBulkTooManyChecks) {
			return h.WriteErrorErr(
				writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
		}

		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// BulkUpdateChecks handles PATCH /api/v1/orgs/:org/checks: one set of
// changes, shaped like a single-check PATCH, applied to every listed check
// (spec 2026-11-05-01).
func (h *Handler) BulkUpdateChecks(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")

	req.Body = http.MaxBytesReader(writer, req.Body, MaxBulkRequestBytes)

	var body BulkUpdateChecksRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	resp, err := h.svc.BulkUpdateChecks(h.discoveryCtx(req.Context(), req), orgSlug, &body)
	if err != nil {
		switch {
		case errors.Is(err, ErrOrganizationNotFound):
			return h.WriteErrorErr(
				writer, req, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
		case IsBulkUpdateRequestError(err):
			return h.WriteErrorErr(
				writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
		default:
			return h.WriteInternalError(writer, req, err)
		}
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// BulkDeleteChecks handles DELETE /api/v1/orgs/:org/checks: deletes the listed
// checks, per check, with the rules of a single delete.
func (h *Handler) BulkDeleteChecks(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")

	req.Body = http.MaxBytesReader(writer, req.Body, MaxBulkRequestBytes)

	var body BulkDeleteChecksRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	resp, err := h.svc.BulkDeleteChecks(req.Context(), orgSlug, &body)
	if err != nil {
		switch {
		case errors.Is(err, ErrOrganizationNotFound):
			return h.WriteErrorErr(
				writer, req, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
		case IsBulkUpdateRequestError(err):
			return h.WriteErrorErr(
				writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
		default:
			return h.WriteInternalError(writer, req, err)
		}
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// ExportChecks handles exporting all checks for an organization as JSON.
func (h *Handler) ExportChecks(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	query := req.URL.Query()

	opts := ListChecksOptions{}

	// Parse optional type filter
	if typeParam := query.Get("type"); typeParam != "" {
		opts.Query = typeParam // Reuse query for type filtering via labels
	}

	// Parse labels filter
	labels, err := ParseLabelsFilter(query.Get("labels"))
	if err != nil {
		return h.WriteErrorErr(
			writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
	}

	opts.Labels = labels

	// Parse checkGroupUid filter
	if checkGroupUID := query.Get("checkGroupUid"); checkGroupUID != "" {
		opts.CheckGroupUID = &checkGroupUID
	}

	doc, err := h.svc.ExportChecks(req.Context(), orgSlug, opts)
	if err != nil {
		return h.handleListError(writer, req, err)
	}

	// Render the v2 wire format: pretty-printed, with the defaults block and
	// duration strings. The document is meant to be read and diffed by humans.
	body, err := MarshalExportDocument(doc)
	if err != nil {
		return h.WriteInternalError(writer, req, err)
	}

	// Set download headers
	writer.Header().Set("Content-Disposition",
		"attachment; filename=\"solidping-checks-"+orgSlug+".json\"")
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(http.StatusOK)
	_, _ = writer.Write(body)

	return nil
}

// ImportChecks handles importing checks from an export document. The body is
// accepted as **JSON or YAML** (sniffed from Content-Type and the first
// non-space byte, exactly like /apply): export emits JSON, but a hand-authored
// or converted manifest is just as likely to be YAML, and both parse to the
// same document.
func (h *Handler) ImportChecks(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	dryRun := req.URL.Query().Get("dryRun") == queryTrue

	body, err := io.ReadAll(req.Body)
	if err != nil {
		return h.WriteValidationError(writer, "Invalid body", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgUnreadableBody},
		})
	}

	doc, err := ParseManifest(body, req.Header.Get("Content-Type"))
	if err != nil {
		return h.WriteValidationError(writer, "Invalid document", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	result, err := h.svc.ImportChecks(h.discoveryCtx(req.Context(), req), orgSlug, doc, dryRun)
	if err != nil {
		switch {
		case errors.Is(err, ErrOrganizationNotFound):
			return h.WriteErrorErr(
				writer, req, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
		case errors.Is(err, ErrUnresolvedSecretRef):
			// Same 400 /apply answers with — the two endpoints take the same
			// document and now judge its references identically.
			return h.WriteErrorErr(
				writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
		default:
			return h.WriteErrorErr(
				writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
		}
	}

	return h.WriteJSON(writer, http.StatusOK, result)
}

// ApplyChecks handles POST /api/v1/orgs/:org/checks/apply — the reconcile
// sibling of import. It accepts a JSON or YAML manifest (the existing export
// document shape, plus an optional managed-label scope and secret references)
// and reconciles the managed scope against it. Admin-only (gated by route
// middleware). Query flags: dryRun, prune, force.
func (h *Handler) ApplyChecks(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	query := req.URL.Query()

	body, err := io.ReadAll(req.Body)
	if err != nil {
		return h.WriteValidationError(writer, "Invalid body", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgUnreadableBody},
		})
	}

	doc, err := ParseManifest(body, req.Header.Get("Content-Type"))
	if err != nil {
		return h.WriteValidationError(writer, "Invalid manifest", []base.ValidationErrorField{
			{Name: fieldBody, Message: err.Error()},
		})
	}

	opts := ApplyOptions{
		DryRun: query.Get("dryRun") == queryTrue,
		Prune:  query.Get("prune") == queryTrue,
		Force:  query.Get("force") == queryTrue,
	}
	if capStr := query.Get("deletionCap"); capStr != "" {
		if parsed, convErr := strconv.Atoi(capStr); convErr == nil && parsed >= 0 {
			opts.DeletionCap = parsed
		}
	}

	result, err := h.svc.ApplyChecks(h.discoveryCtx(req.Context(), req), orgSlug, doc, opts)
	if err != nil {
		switch {
		case errors.Is(err, ErrOrganizationNotFound):
			return h.WriteErrorErr(
				writer, req, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
		case errors.Is(err, ErrDeletionCapExceeded):
			return h.WriteErrorErr(
				writer, req, http.StatusConflict, base.ErrorCodeConflict, err.Error(), err)
		case errors.Is(err, ErrUnresolvedSecretRef):
			return h.WriteErrorErr(
				writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
		default:
			return h.WriteErrorErr(
				writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
		}
	}

	return h.WriteJSON(writer, http.StatusOK, result)
}

// handleListError handles errors from ListChecks.
func (h *Handler) handleListError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	case errors.Is(err, ErrInvalidCursor):
		return h.WriteErrorErr(
			writer, request, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid cursor parameter", err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// writeInternalFieldError renders the refusal of a client-supplied `internal`
// as a field-level VALIDATION_ERROR (spec 2026-08-27-01). Naming the field is
// the whole point: the caller has to be able to tell WHICH property of its
// payload the server will not take, or it just retries the same body.
func (h *Handler) writeInternalFieldError(writer http.ResponseWriter) error {
	return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
		{Name: fieldInternal, Message: msgInternalNotWritable},
	})
}

// writeAccessError answers the two refusals that come from who the caller
// is: a team right that does not cover the check (spec 2026-12-08-03) and the
// demo's read-only catalog.
func (h *Handler) writeAccessError(writer http.ResponseWriter, request *http.Request, err error) (bool, error) {
	if handled, templateErr := h.writeTemplateError(writer, request, err); handled {
		return true, templateErr
	}

	switch {
	case errors.Is(err, teamaccess.ErrForbidden):
		return true, h.WriteErrorErr(
			writer, request, http.StatusForbidden, base.ErrorCodeForbidden, teamForbiddenMessage, err)
	case errors.Is(err, ErrDemoReadOnly):
		return true, h.writeDemoReadOnlyError(writer, request, err)
	case errors.Is(err, ErrDiscoveryAdminOnly):
		return true, h.WriteErrorErr(
			writer, request, http.StatusForbidden, base.ErrorCodeForbidden, ErrDiscoveryAdminOnly.Error(), err)
	default:
		return false, nil
	}
}

// handleCreateError handles errors from CreateCheck.
func (h *Handler) handleCreateError(writer http.ResponseWriter, request *http.Request, err error) error {
	if handled, accessErr := h.writeAccessError(writer, request, err); handled {
		return accessErr
	}

	if handled, writeErr := h.writeConfigOrSealingError(writer, request, err); handled {
		return writeErr
	}

	switch {
	case isDemoFieldError(err):
		return h.WriteValidationError(writer, "Not available in the demo", []base.ValidationErrorField{
			{Name: demoFieldName(err), Message: err.Error()},
		})
	case errors.Is(err, ErrInternalFieldNotWritable):
		return h.writeInternalFieldError(writer)
	case errors.Is(err, entcore.ErrEntitlementExceeded):
		var qe *entcore.QuotaError
		if !errors.As(err, &qe) {
			return h.WriteInternalError(writer, request, err)
		}
		body := entitlementshandler.FormatQuotaError(qe)
		body["code"] = string(base.ErrorCodeQuotaExceeded)

		return h.WriteJSON(writer, http.StatusPaymentRequired, body)
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	case errors.Is(err, ErrInvalidCheckType):
		return h.WriteErrorErr(
			writer, request, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid check type", err)
	case errors.Is(err, ErrNoAgentsToSealTo):
		return h.WriteErrorErr(
			writer, request, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
	case isCheckFieldValidationError(err):
		return h.writeCheckFieldValidationError(writer, request, err)
	case errors.Is(err, ErrSlugConflict):
		return h.WriteValidationError(writer, "Slug already exists", []base.ValidationErrorField{
			{
				Name:    fieldSlug,
				Message: msgSlugConflictOrg,
			},
		})
	case errors.Is(err, errCheckNameRequired):
		return h.WriteValidationError(writer, "Invalid name", []base.ValidationErrorField{
			{Name: fieldName, Message: msgNameRequired},
		})
	case errors.Is(err, ErrInvalidSlugFormat):
		return h.WriteValidationError(writer, "Invalid slug format", []base.ValidationErrorField{
			{
				Name: fieldSlug,
				Message: "Slug must start with a lowercase letter, be 3-100 characters, " +
					"and contain only lowercase letters, digits, or hyphens. UUIDs are not allowed.",
			},
		})
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// handleGetError handles errors from GetCheck.
func (h *Handler) handleGetError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	case errors.Is(err, ErrCheckNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeCheckNotFound, "Check not found", err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// handleUpdateError handles errors from UpdateCheck.
func (h *Handler) handleUpdateError(writer http.ResponseWriter, request *http.Request, err error) error {
	if handled, accessErr := h.writeAccessError(writer, request, err); handled {
		return accessErr
	}

	if handled, sealErr := h.writeSealingError(writer, request, err); handled {
		return sealErr
	}

	// Configuration validation errors (e.g. the uniform per-check timeout
	// cap) surface as field-level VALIDATION_ERRORs, same as on create.
	if configErr := checkerdef.IsConfigError(err); configErr != nil {
		return h.WriteValidationError(writer, "Configuration validation failed", []base.ValidationErrorField{
			{
				Name:    configErr.Parameter,
				Message: configErr.Message,
				Rule:    configErr.Rule,
			},
		})
	}

	switch {
	case isDemoFieldError(err):
		return h.WriteValidationError(writer, "Not available in the demo", []base.ValidationErrorField{
			{Name: demoFieldName(err), Message: err.Error()},
		})
	case errors.Is(err, ErrInternalFieldNotWritable):
		return h.writeInternalFieldError(writer)
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	case errors.Is(err, ErrCheckNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeCheckNotFound, "Check not found", err)
	case errors.Is(err, ErrTunnelRegionNarrowed):
		return h.WriteErrorErr(
			writer, request, http.StatusConflict, base.ErrorCodeConflict, err.Error(), err)
	case errors.Is(err, ErrNoAgentsToSealTo):
		return h.WriteErrorErr(
			writer, request, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
	case isCheckFieldValidationError(err):
		return h.writeCheckFieldValidationError(writer, request, err)
	case errors.Is(err, ErrSlugConflict):
		return h.WriteValidationError(writer, "Slug already exists", []base.ValidationErrorField{
			{
				Name:    fieldSlug,
				Message: msgSlugConflictOrg,
			},
		})
	case errors.Is(err, errCheckNameRequired):
		return h.WriteValidationError(writer, "Invalid name", []base.ValidationErrorField{
			{Name: fieldName, Message: msgNameRequired},
		})
	case errors.Is(err, ErrInvalidSlugFormat):
		return h.WriteValidationError(writer, "Invalid slug format", []base.ValidationErrorField{
			{
				Name: fieldSlug,
				Message: "Slug must start with a lowercase letter, be 3-100 characters, " +
					"and contain only lowercase letters, digits, or hyphens. UUIDs are not allowed.",
			},
		})
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// isCheckFieldValidationError reports whether err is one of the request-field
// validation failures (incident periods, flapping knobs, or per-type period
// bounds) that should surface as a 400 VALIDATION_ERROR rather than a 500.
// These are returned (possibly wrapped) by CreateCheck / UpdateCheck.
func isCheckFieldValidationError(err error) bool {
	return models.IsLabelValidationError(err) ||
		errors.Is(err, ErrCheckGroupNotFound) ||
		errors.Is(err, errIncidentPeriodOutOfRange) ||
		errors.Is(err, errReminderIntervalOutOfRange) ||
		errors.Is(err, errRegionSpreadOutOfRange) ||
		// A legacy `@<org>/<slug>` region naming somebody ELSE's org is a
		// caller mistake (or an attempt), not a server fault — 400, never 500.
		errors.Is(err, regions.ErrForeignPrivateRegion) ||
		errors.Is(err, regions.ErrInvalidPrivateRegionSlug) ||
		errors.Is(err, errFlappingWindowNegative) ||
		errors.Is(err, errFlapBackoffTooSmall) ||
		errors.Is(err, errMaxRecoveryMultTooSmall) ||
		errors.Is(err, errInvalidTraceroutePolicy) ||
		errors.Is(err, errResolveOpenNeedsDisable) ||
		errors.Is(err, errInvalidFailQuorum) ||
		// Placement (spec 2026-09-25-06): a contradictory or unplaceable
		// placement request is the caller's to fix.
		isPlacementError(err) ||
		isNamedFieldError(err)
}

// isNamedFieldError reports the errors that name their request field: a
// malformed or out-of-bounds duration, and `"sample": true`.
func isNamedFieldError(err error) bool {
	return isDurationFieldError(err) || errors.Is(err, errSampleNotSettable)
}

// isDurationFieldError reports a period outside its type's bounds, or a
// malformed period / regionSpread (issue #1440).
func isDurationFieldError(err error) bool {
	return errors.As(err, new(*periodBoundError)) || errors.As(err, new(*durationFieldError))
}

// writeCheckFieldValidationError answers an isCheckFieldValidationError error
// with a 400 VALIDATION_ERROR. A malformed duration (issue #1440) also names
// its field, so a client can point at it.
func (h *Handler) writeCheckFieldValidationError(
	writer http.ResponseWriter, request *http.Request, err error,
) error {
	// A placement rejection carries a machine-readable finding: the dashboard
	// localizes it by rule (`checks:validation.placement.<rule>`), while curl
	// and CLI users keep the English message verbatim in fields[0].message.
	if isPlacementError(err) {
		return h.WriteJSON(writer, http.StatusBadRequest, base.ValidationError{
			Title: "Invalid placement",
			Code:  string(base.ErrorCodeValidationError),
			Fields: []base.ValidationErrorField{{
				Name:    placementFieldOf(err),
				Message: err.Error(),
				Code:    CodeInvalidPlacement,
				Rule:    placementRuleOf(err),
			}},
		})
	}

	if errors.Is(err, errSampleNotSettable) {
		return h.WriteJSON(writer, http.StatusBadRequest, base.ValidationError{
			Title:  "Invalid " + sampleFieldName,
			Code:   string(base.ErrorCodeValidationError),
			Fields: []base.ValidationErrorField{{Name: sampleFieldName, Message: err.Error()}},
		})
	}

	var fieldErr *durationFieldError
	if !errors.As(err, &fieldErr) {
		return h.WriteErrorErr(
			writer, request, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
	}

	return h.WriteJSON(writer, http.StatusBadRequest, base.ValidationError{
		Title: "Invalid " + fieldErr.Field,
		Code:  string(base.ErrorCodeValidationError),
		Fields: []base.ValidationErrorField{
			{Name: fieldErr.Field, Message: fieldErr.Error(), Code: fieldErr.Code},
		},
	})
}

// handleUpsertError handles errors from UpsertCheck.
func (h *Handler) handleUpsertError(writer http.ResponseWriter, request *http.Request, err error) error {
	if handled, templateErr := h.writeTemplateError(writer, request, err); handled {
		return templateErr
	}

	if errors.Is(err, ErrDiscoveryAdminOnly) {
		return h.WriteErrorErr(
			writer, request, http.StatusForbidden, base.ErrorCodeForbidden, ErrDiscoveryAdminOnly.Error(), err)
	}

	if handled, sealErr := h.writeSealingError(writer, request, err); handled {
		return sealErr
	}

	if configErr := checkerdef.IsConfigError(err); configErr != nil {
		return h.WriteValidationError(writer, "Configuration validation failed", []base.ValidationErrorField{
			{
				Name:    configErr.Parameter,
				Message: configErr.Message,
				Rule:    configErr.Rule,
			},
		})
	}

	switch {
	case errors.Is(err, ErrDemoReadOnly):
		return h.writeDemoReadOnlyError(writer, request, err)
	case isDemoFieldError(err):
		return h.WriteValidationError(writer, "Not available in the demo", []base.ValidationErrorField{
			{Name: demoFieldName(err), Message: err.Error()},
		})
	case errors.Is(err, ErrInternalFieldNotWritable):
		return h.writeInternalFieldError(writer)
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	case errors.Is(err, ErrInvalidCheckType):
		return h.WriteValidationError(writer, "Invalid check type", []base.ValidationErrorField{
			{
				Name:    fieldType,
				Message: "Unsupported check type",
			},
		})
	case isCheckFieldValidationError(err):
		return h.writeCheckFieldValidationError(writer, request, err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// handleDeleteError handles errors from DeleteCheck.
func (h *Handler) handleDeleteError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	case errors.Is(err, teamaccess.ErrForbidden):
		return h.WriteErrorErr(
			writer, request, http.StatusForbidden, base.ErrorCodeForbidden, teamForbiddenMessage, err)
	case errors.Is(err, ErrDemoReadOnly):
		return h.writeDemoReadOnlyError(writer, request, err)
	case isDemoFieldError(err):
		return h.WriteValidationError(writer, "Not available in the demo", []base.ValidationErrorField{
			{Name: demoFieldName(err), Message: err.Error()},
		})
	case errors.Is(err, ErrTunnelInUse), errors.Is(err, ErrBrokerCheckInUse),
		errors.Is(err, ErrDiscoverySourceInUse):
		return h.WriteErrorErr(
			writer, request, http.StatusConflict, base.ErrorCodeConflict, err.Error(), err)
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	case errors.Is(err, ErrCheckNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeCheckNotFound, "Check not found", err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// handleCloneError handles errors from CloneCheck.
func (h *Handler) handleCloneError(writer http.ResponseWriter, request *http.Request, err error) error {
	if handled, templateErr := h.writeTemplateError(writer, request, err); handled {
		return templateErr
	}

	// A clone re-runs the config rules on the copied config (spec
	// 2026-10-16-03), so a refused one answers like create does.
	if configErr := checkerdef.IsConfigError(err); configErr != nil {
		return h.WriteValidationError(writer, "Configuration validation failed", []base.ValidationErrorField{
			{
				Name:    configErr.Parameter,
				Message: configErr.Message,
				Rule:    configErr.Rule,
			},
		})
	}

	switch {
	case errors.Is(err, teamaccess.ErrForbidden):
		return h.WriteErrorErr(
			writer, request, http.StatusForbidden, base.ErrorCodeForbidden, teamForbiddenMessage, err)
	case errors.Is(err, ErrDiscoveryAdminOnly):
		return h.WriteErrorErr(
			writer, request, http.StatusForbidden, base.ErrorCodeForbidden, ErrDiscoveryAdminOnly.Error(), err)
	case errors.Is(err, ErrDemoReadOnly):
		return h.writeDemoReadOnlyError(writer, request, err)
	case isDemoFieldError(err):
		return h.WriteValidationError(writer, "Not available in the demo", []base.ValidationErrorField{
			{Name: demoFieldName(err), Message: err.Error()},
		})
	case errors.Is(err, entcore.ErrEntitlementExceeded):
		var qe *entcore.QuotaError
		if !errors.As(err, &qe) {
			return h.WriteInternalError(writer, request, err)
		}
		body := entitlementshandler.FormatQuotaError(qe)
		body["code"] = string(base.ErrorCodeQuotaExceeded)

		return h.WriteJSON(writer, http.StatusPaymentRequired, body)
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	case errors.Is(err, ErrCheckNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeCheckNotFound, "Check not found", err)
	case errors.Is(err, ErrSlugConflict):
		return h.WriteValidationError(writer, "Slug already exists", []base.ValidationErrorField{
			{
				Name:    fieldSlug,
				Message: msgSlugConflictOrg,
			},
		})
	case errors.Is(err, errCheckNameRequired):
		return h.WriteValidationError(writer, "Invalid name", []base.ValidationErrorField{
			{Name: fieldName, Message: msgNameRequired},
		})
	case errors.Is(err, ErrInvalidSlugFormat):
		return h.WriteValidationError(writer, "Invalid slug format", []base.ValidationErrorField{
			{
				Name: fieldSlug,
				Message: "Slug must start with a lowercase letter, be 3-100 characters, " +
					"and contain only lowercase letters, digits, or hyphens. UUIDs are not allowed.",
			},
		})
	case errors.Is(err, ErrCheckGroupNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// writeDemoReadOnlyError answers the demo ownership refusal with the dedicated
// DEMO_READ_ONLY code rather than a plain FORBIDDEN, matching the route-level
// guard. The dashboard keys off that code to show a toast instead of the dead
// "Permission denied" page.
func (h *Handler) writeDemoReadOnlyError(
	writer http.ResponseWriter, request *http.Request, err error,
) error {
	return h.WriteErrorErr(writer, request, http.StatusForbidden,
		base.ErrorCodeDemoReadOnly, auth.DemoWriteMessage, err)
}
