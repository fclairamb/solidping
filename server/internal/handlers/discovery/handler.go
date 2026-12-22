package discovery

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	disc "github.com/fclairamb/solidping/server/internal/discovery"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/listingtask"
	mw "github.com/fclairamb/solidping/server/internal/middleware"
)

const (
	// ErrorCodeDiscoveryAlreadyRunning is returned when a scan is already in progress for the org.
	ErrorCodeDiscoveryAlreadyRunning base.ErrorCode = "DISCOVERY_ALREADY_RUNNING"
	// ErrorCodeDiscoveryRegionUnavailable is returned when a row was found from a private region the org no longer has.
	ErrorCodeDiscoveryRegionUnavailable base.ErrorCode = "DISCOVERY_REGION_UNAVAILABLE"
	// keyData is the standard JSON response wrapper key.
	keyData = "data"
	// queryTrue is the value that turns a boolean query parameter on.
	queryTrue = "true"
)

// isAdmin returns true if the request context has an admin or super admin role.
func isAdmin(req *http.Request) bool {
	claims, ok := mw.GetClaimsFromContext(req.Context())
	if !ok || claims == nil {
		return false
	}

	return claims.HasOrgRole(models.MemberRoleAdmin)
}

// Handler provides HTTP handlers for network discovery endpoints.
type Handler struct {
	base.HandlerBase
	svc *Service
}

// NewHandler creates a new discovery handler.
func NewHandler(svc *Service, cfg *config.Config) *Handler {
	return &Handler{
		HandlerBase: base.NewHandlerBase(cfg),
		svc:         svc,
	}
}

// RegisterRoutes registers discovery routes on the given router group.
// The group must already point to /orgs/:org/discovery and have RequireAuth + RequireOrgAccess applied.
func (h *Handler) RegisterRoutes(group *httpx.Group) {
	group.GET("/checks", h.ListChecks)
	group.POST("/checks/promote", h.PromoteChecks)
	group.POST("/checks/:uid/restore", h.RestoreCheck)
	group.DELETE("/checks/:uid", h.DismissCheck)
	group.DELETE("/checks", h.DismissGroup)
	group.GET("/sources", h.ListSources)
}

// RegisterCheckRoutes registers the discovery routes of a check. The group
// must point to /orgs/:org/checks with the org middlewares applied.
func (h *Handler) RegisterCheckRoutes(group *httpx.Group) {
	group.POST("/:checkUid/discovery/run", h.RunListing)
}

// ListChecks handles GET /orgs/:org/discovery/checks.
func (h *Handler) ListChecks(writer http.ResponseWriter, req *http.Request) error {
	org, _ := mw.GetOrganizationFromContext(req.Context())
	if org == nil {
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "organization not found")
	}

	queryParams := req.URL.Query()
	opts := ListChecksOptions{
		JobUID:      queryParams.Get("jobUid"),
		SourceCheck: queryParams.Get("sourceCheckUid"),
		FromScans:   queryParams.Get("fromScans") == queryTrue,
		Group:       queryParams.Get("group"),
		States:      splitList(queryParams.Get("state")),
	}

	// The rows a check found are admin only, like the rest of discovery from
	// a check (spec 2026-12-19-02).
	if opts.SourceCheck != "" && !isAdmin(req) {
		return h.WriteError(writer, http.StatusForbidden, base.ErrorCodeForbidden, "admin access required")
	}

	if promoted := queryParams.Get("promoted"); promoted != "" {
		b := promoted == queryTrue
		opts.Promoted = &b
	}

	// ?source=lan,freebox — singular param, comma-separated per the API
	// convention. Blank segments are skipped.
	if source := queryParams.Get("source"); source != "" {
		for _, part := range strings.Split(source, ",") {
			if part = strings.TrimSpace(part); part != "" {
				opts.Sources = append(opts.Sources, models.DiscoverySource(part))
			}
		}
	}

	rows, err := h.svc.ListDiscoveredChecks(req.Context(), org.UID, &opts)

	switch {
	case errors.Is(err, ErrInvalidState), errors.Is(err, ErrInvalidJobUID):
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error())
	case errors.Is(err, ErrSourceNotFound):
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeCheckNotFound, "check not found")
	case err != nil:
		return h.WriteInternalError(writer, req, err)
	}

	out := make([]DiscoveredCheckResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, discoveredCheckResponse(row))
	}

	return h.WriteJSON(writer, http.StatusOK, map[string]any{keyData: out})
}

// DiscoveredCheckResponse is a discovered check with its state.
type DiscoveredCheckResponse struct {
	*models.DiscoveredCheck

	State string `json:"state"`
	// Automatic is set on a promoted row whose check a listing created (spec
	// 2026-12-22-01).
	Automatic bool `json:"automatic,omitempty"`
}

func discoveredCheckResponse(row *models.DiscoveredCheck) DiscoveredCheckResponse {
	return DiscoveredCheckResponse{DiscoveredCheck: row, State: row.State(), Automatic: disc.CreatedAutomatically(row)}
}

// splitList splits a comma-separated query parameter, skipping blanks.
func splitList(value string) []string {
	var out []string

	for _, part := range strings.Split(value, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}

	return out
}

// RestoreCheck handles POST /orgs/:org/discovery/checks/:uid/restore: it
// clears the dismissal of a row. Admin only.
func (h *Handler) RestoreCheck(writer http.ResponseWriter, req *http.Request) error {
	if !isAdmin(req) {
		return h.WriteError(writer, http.StatusForbidden, base.ErrorCodeForbidden, "admin access required")
	}

	org, _ := mw.GetOrganizationFromContext(req.Context())
	if org == nil {
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "organization not found")
	}

	row, err := h.svc.RestoreCheck(req.Context(), org.UID, httpx.Param(req, "uid"))

	switch {
	case errors.Is(err, ErrCheckNotFound):
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeNotFound, "discovered check not found")
	case errors.Is(err, ErrNotDismissed):
		return h.WriteError(writer, http.StatusConflict, base.ErrorCodeConflict, "discovered check is not dismissed")
	case err != nil:
		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, map[string]any{
		keyData: discoveredCheckResponse(row),
	})
}

// ListSources handles GET /orgs/:org/discovery/sources: the checks with
// discovery on and their listing state per region. Admin only.
func (h *Handler) ListSources(writer http.ResponseWriter, req *http.Request) error {
	if !isAdmin(req) {
		return h.WriteError(writer, http.StatusForbidden, base.ErrorCodeForbidden, "admin access required")
	}

	org, _ := mw.GetOrganizationFromContext(req.Context())
	if org == nil {
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "organization not found")
	}

	sources, err := h.svc.ListSources(req.Context(), org.UID, req.URL.Query().Get("checkUid"))
	if errors.Is(err, ErrSourceNotFound) {
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeCheckNotFound, "check not found")
	} else if err != nil {
		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, map[string]any{keyData: sources})
}

// RunListingRequest is the optional body of "Discover now".
type RunListingRequest struct {
	Region string `json:"region,omitempty"`
}

// RunListing handles POST /orgs/:org/checks/:checkUid/discovery/run: a
// listing now, in every region of the check or the one named. Admin only.
// 202 with the outcome per region, 409 when discovery is off for the check.
func (h *Handler) RunListing(writer http.ResponseWriter, req *http.Request) error {
	if !isAdmin(req) {
		return h.WriteError(writer, http.StatusForbidden, base.ErrorCodeForbidden, "admin access required")
	}

	org, _ := mw.GetOrganizationFromContext(req.Context())
	if org == nil {
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "organization not found")
	}

	var body RunListingRequest
	if req.ContentLength != 0 {
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, "invalid request body")
		}
	}

	outcomes, err := h.svc.RunListing(req.Context(), org.UID, httpx.Param(req, "checkUid"), body.Region)

	switch {
	case errors.Is(err, ErrSourceNotFound):
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeCheckNotFound, "check not found")
	case errors.Is(err, listingtask.ErrDiscoveryOff):
		return h.WriteError(writer, http.StatusConflict, base.ErrorCodeConflict, err.Error())
	case errors.Is(err, listingtask.ErrUnknownRegion):
		return h.WriteError(writer, http.StatusUnprocessableEntity, base.ErrorCodeValidationError, err.Error())
	case err != nil:
		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusAccepted, map[string]any{keyData: outcomes})
}

// PromoteChecks handles POST /orgs/:org/discovery/checks/promote. Admin only.
func (h *Handler) PromoteChecks(writer http.ResponseWriter, req *http.Request) error {
	if !isAdmin(req) {
		return h.WriteError(writer, http.StatusForbidden, base.ErrorCodeForbidden, "admin access required")
	}

	org, _ := mw.GetOrganizationFromContext(req.Context())
	if org == nil {
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "organization not found")
	}

	var promoteReq PromoteRequest
	if err := json.NewDecoder(req.Body).Decode(&promoteReq); err != nil {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, "invalid request body")
	}

	if len(promoteReq.UIDs) == 0 {
		return h.WriteError(
			writer, http.StatusUnprocessableEntity, base.ErrorCodeValidationError, "at least one uid is required",
		)
	}

	org2, err := h.svc.dbSvc.GetOrganization(req.Context(), org.UID)
	if err != nil {
		return h.WriteInternalError(writer, req, err)
	}

	checkResps, err := h.svc.PromoteChecks(req.Context(), org.UID, org2.Slug, promoteReq)

	switch {
	case errors.Is(err, ErrCheckNotFound):
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeNotFound, "discovered check not found")
	case errors.Is(err, ErrAlreadyPromoted):
		return h.WriteError(writer, http.StatusConflict, base.ErrorCodeConflict, "discovered check already promoted")
	case errors.Is(err, ErrRegionUnavailable):
		return h.WriteError(
			writer, http.StatusUnprocessableEntity, ErrorCodeDiscoveryRegionUnavailable, err.Error(),
		)
	case errors.Is(err, ErrInvalidRelation):
		return h.WriteError(writer, http.StatusUnprocessableEntity, base.ErrorCodeValidationError, err.Error())
	case errors.Is(err, checks.ErrSourceSecretsSealed):
		return h.WriteError(writer, http.StatusConflict, base.ErrorCodeConflict,
			"the listing check's secrets are encrypted in the browser: create this check by hand and type them again")
	case err != nil:
		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusCreated, map[string]any{keyData: checkResps})
}

// DismissCheck handles DELETE /orgs/:org/discovery/checks/:uid. Admin only.
func (h *Handler) DismissCheck(writer http.ResponseWriter, req *http.Request) error {
	if !isAdmin(req) {
		return h.WriteError(writer, http.StatusForbidden, base.ErrorCodeForbidden, "admin access required")
	}

	org, _ := mw.GetOrganizationFromContext(req.Context())
	if org == nil {
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "organization not found")
	}

	uid := httpx.Param(req, "uid")

	err := h.svc.SoftDeleteCheck(req.Context(), org.UID, uid)
	if errors.Is(err, ErrCheckNotFound) {
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeNotFound, "discovered check not found")
	} else if err != nil {
		return h.WriteInternalError(writer, req, err)
	}

	writer.WriteHeader(http.StatusNoContent)

	return nil
}

// DismissGroup handles DELETE /orgs/:org/discovery/checks?jobUid=&group=.
// Admin only. Soft-deletes every check in a group.
func (h *Handler) DismissGroup(writer http.ResponseWriter, req *http.Request) error {
	if !isAdmin(req) {
		return h.WriteError(writer, http.StatusForbidden, base.ErrorCodeForbidden, "admin access required")
	}

	org, _ := mw.GetOrganizationFromContext(req.Context())
	if org == nil {
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "organization not found")
	}

	queryParams := req.URL.Query()

	group := queryParams.Get("group")
	if group == "" {
		return h.WriteError(writer, http.StatusUnprocessableEntity, base.ErrorCodeValidationError, "group is required")
	}

	_, err := h.svc.SoftDeleteGroup(req.Context(), org.UID, queryParams.Get("jobUid"), group, queryParams.Get("region"))

	switch {
	case errors.Is(err, ErrInvalidJobUID):
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error())
	case errors.Is(err, ErrCheckNotFound):
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeNotFound, "no checks found for group")
	case err != nil:
		return h.WriteInternalError(writer, req, err)
	}

	writer.WriteHeader(http.StatusNoContent)

	return nil
}
