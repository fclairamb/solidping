// Package results provides handlers for results listing endpoints.
package results

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/archive"
	"github.com/fclairamb/solidping/server/internal/checkfilter"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/regions"
)

// Handler handles HTTP requests for results.
type Handler struct {
	base.HandlerBase
	svc *Service
}

// NewHandler creates a new results handler.
func NewHandler(service *Service, cfg *config.Config) *Handler {
	return &Handler{
		HandlerBase: base.NewHandlerBase(cfg),
		svc:         service,
	}
}

// ListResults handles GET /api/v1/orgs/:org/results.
func (h *Handler) ListResults(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")

	// Parse query parameters
	opts := ListResultsOptions{}
	query := req.URL.Query()

	// checkUid - comma-separated check UIDs or slugs
	checks, checksErr := checkfilter.Split(query.Get("checkUid"))
	if checksErr != nil {
		return h.WriteError(
			writer, http.StatusBadRequest, base.ErrorCodeValidationError, checksErr.Error())
	}
	opts.Checks = checks

	// checkType - comma-separated check types
	if checkTypeParam := query.Get("checkType"); checkTypeParam != "" {
		opts.CheckTypes = strings.Split(checkTypeParam, ",")
	}

	// status - comma-separated statuses (up, down, unknown)
	if statusParam := query.Get("status"); statusParam != "" {
		opts.Statuses = strings.Split(statusParam, ",")
	}

	// region - comma-separated regions
	if regionParam := query.Get("region"); regionParam != "" {
		opts.Regions = strings.Split(regionParam, ",")
	}

	// periodType - comma-separated period types
	if periodTypeParam := query.Get("periodType"); periodTypeParam != "" {
		opts.PeriodTypes = strings.Split(periodTypeParam, ",")
	}

	// periodStartAfter - RFC3339 timestamp
	periodStart, parseErr := parseRFC3339(query.Get("periodStartAfter"))
	if parseErr != nil {
		return h.WriteError(
			writer, http.StatusBadRequest, base.ErrorCodeValidationError,
			"Invalid periodStartAfter: must be RFC3339")
	}
	opts.PeriodStartAfter = periodStart

	// periodEndBefore - RFC3339 timestamp
	periodEnd, parseErr := parseRFC3339(query.Get("periodEndBefore"))
	if parseErr != nil {
		return h.WriteError(
			writer, http.StatusBadRequest, base.ErrorCodeValidationError,
			"Invalid periodEndBefore: must be RFC3339")
	}
	opts.PeriodEndBefore = periodEnd

	// cursor for pagination
	opts.Cursor = query.Get("cursor")

	// limit (canonical) or size (deprecated alias) — default 100, max 1000.
	limit, err := base.ParsePageLimit(query, 100, 1000)
	if err != nil {
		return h.WriteErrorErr(
			writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid limit parameter", err)
	}
	opts.Size = limit

	// with - comma-separated optional fields
	if withParam := query.Get("with"); withParam != "" {
		opts.With = strings.Split(withParam, ",")
	}

	// Call service
	results, err := h.svc.ListResults(req.Context(), orgSlug, &opts)
	if err != nil {
		return h.handleListError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, results)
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

func (h *Handler) handleListError(writer http.ResponseWriter, request *http.Request, err error) error {
	var (
		tooMany      *TooManyResultsError
		tooManyFiles *archive.TooManyFilesError
	)

	switch {
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	case errors.Is(err, ErrInvalidCursor):
		return h.WriteErrorErr(
			writer, request, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid cursor", err)
	case errors.Is(err, ErrWindowTooLong):
		return h.WriteErrorErr(
			writer, request, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
	case errors.As(err, &tooMany):
		return h.WriteErrorErr(
			writer, request, http.StatusBadRequest, base.ErrorCodeTooManyResults, tooMany.Error(), err)
	case errors.As(err, &tooManyFiles):
		return h.WriteErrorErr(
			writer, request, http.StatusBadRequest, base.ErrorCodeTooManyResults, tooManyFiles.Error(), err)
	case errors.Is(err, regions.ErrForeignPrivateRegion):
		// A legacy `@<org>/<slug>` region naming somebody else's org. Answering
		// 400 rather than an empty series is deliberate: an unexplained empty
		// chart is the exact failure mode this spec exists to remove.
		return h.WriteErrorErr(
			writer, request, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// GetResult handles GET /api/v1/orgs/:org/checks/:check/results/:uid.
// Returns the result row, falling back to the smallest covering aggregation
// when the raw row has been rolled up. An optional comma-separated ?region=
// narrows the previous/next neighbor scope only — the row itself is always
// resolved by UID regardless of region.
func (h *Handler) GetResult(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	checkIdent := httpx.Param(req, "check")
	resultUID := httpx.Param(req, "uid")

	var regionFilter []string
	if regionParam := req.URL.Query().Get("region"); regionParam != "" {
		regionFilter = strings.Split(regionParam, ",")
	}

	resp, err := h.svc.GetResult(req.Context(), orgSlug, checkIdent, resultUID, regionFilter)
	if err != nil {
		switch {
		case errors.Is(err, ErrOrganizationNotFound):
			return h.WriteErrorErr(
				writer, req, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
		case errors.Is(err, ErrCheckNotFound):
			return h.WriteErrorErr(
				writer, req, http.StatusNotFound, base.ErrorCodeCheckNotFound, "Check not found", err)
		case errors.Is(err, ErrResultNotFound):
			return h.WriteErrorErr(
				writer, req, http.StatusNotFound, base.ErrorCodeResultNotFound, "Result not found", err)
		case errors.Is(err, regions.ErrForeignPrivateRegion):
			return h.WriteErrorErr(
				writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
		default:
			return h.WriteInternalError(writer, req, err)
		}
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// ResetHistory handles DELETE /api/v1/orgs/:org/checks/:checkUid/results
// (issue #1211): it deletes the history of the check before the required
// `before` RFC 3339 date. Org admins only (route middleware). `dryRun=true`
// returns the effective date and the counts without deleting anything.
func (h *Handler) ResetHistory(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	checkIdent := httpx.Param(req, "checkUid")
	query := req.URL.Query()

	rawBefore := query.Get("before")
	if rawBefore == "" {
		return h.WriteValidationError(writer, "Missing date", []base.ValidationErrorField{
			{Name: "before", Message: "before is required (RFC 3339 date)"},
		})
	}

	before, err := time.Parse(time.RFC3339, rawBefore)
	if err != nil {
		return h.WriteValidationError(writer, "Invalid date", []base.ValidationErrorField{
			{Name: "before", Message: "before must be an RFC 3339 date"},
		})
	}

	resp, err := h.svc.ResetHistory(req.Context(), orgSlug, checkIdent, before, query.Get("dryRun") == "true")
	if err != nil {
		switch {
		case errors.Is(err, ErrOrganizationNotFound):
			return h.WriteErrorErr(
				writer, req, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
		case errors.Is(err, ErrCheckNotFound):
			return h.WriteErrorErr(
				writer, req, http.StatusNotFound, base.ErrorCodeCheckNotFound, "Check not found", err)
		default:
			return h.WriteInternalError(writer, req, err)
		}
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}
