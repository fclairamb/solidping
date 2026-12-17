package labels

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkfilter"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

const (
	defaultLimit = 50
	maxLimit     = 200
	jsonDataKey  = "data"
)

// Handler exposes the label autocomplete API.
type Handler struct {
	base.HandlerBase
	svc *Service
}

// NewHandler builds a Handler.
func NewHandler(svc *Service, cfg *config.Config) *Handler {
	return &Handler{
		HandlerBase: base.NewHandlerBase(cfg),
		svc:         svc,
	}
}

// ListLabels handles GET /api/v1/orgs/:org/labels.
func (h *Handler) ListLabels(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	query := req.URL.Query()

	key := query.Get("key")
	prefix := query.Get("q")

	limit := defaultLimit
	if limitParam := query.Get("limit"); limitParam != "" {
		parsed, err := strconv.Atoi(limitParam)
		if err != nil {
			return h.WriteErrorErr(
				writer, req, http.StatusBadRequest, base.ErrorCodeValidationError,
				"Invalid limit parameter", err)
		}

		if parsed < 1 {
			return h.WriteError(
				writer, http.StatusBadRequest, base.ErrorCodeValidationError,
				"Limit must be at least 1")
		}

		limit = parsed
	}

	if limit > maxLimit {
		limit = maxLimit
	}

	filter, err := parseSelectionFilter(query)
	if err != nil {
		return h.WriteErrorErr(
			writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
	}

	suggestions, err := h.svc.ListLabels(req.Context(), orgSlug, key, prefix, limit, filter)
	if err != nil {
		return h.handleListError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, map[string]any{jsonDataKey: suggestions})
}

// parseSelectionFilter reads the checks-list filter parameters (labels, status,
// type, checkGroupUid, internal, checkQuery) that scope the counts to the
// current selection. It returns nil when none is present, which keeps the
// org-wide counts.
func parseSelectionFilter(query url.Values) (*models.ListChecksFilter, error) {
	labels, err := checks.ParseLabelsFilter(query.Get("labels"))
	if err != nil {
		return nil, err
	}

	types, err := checks.ParseTypeFilter(query.Get("type"))
	if err != nil {
		return nil, err
	}

	filter := &models.ListChecksFilter{
		Labels: labels,
		Types:  types,
		Query:  strings.Join(checkfilter.SearchTerms(query.Get("checkQuery")), " "),
	}

	if group := query.Get("checkGroupUid"); group != "" {
		filter.CheckGroupUID = &group
	}

	if internal := query.Get("internal"); internal != "" {
		filter.Internal = &internal
	}

	if statusParam := query.Get("status"); statusParam != "" {
		statuses, disabled, err := checks.ParseStatusFilter(statusParam)
		if err != nil {
			return nil, err
		}

		filter.Statuses = statuses
		filter.StatusDisabled = disabled
	}

	if len(filter.Labels) == 0 && len(filter.Types) == 0 && filter.Query == "" &&
		filter.CheckGroupUID == nil && filter.Internal == nil && len(filter.Statuses) == 0 && !filter.StatusDisabled {
		return nil, nil //nolint:nilnil // nil filter means "no selection"
	}

	return filter, nil
}

func (h *Handler) handleListError(writer http.ResponseWriter, request *http.Request, err error) error {
	if errors.Is(err, ErrOrganizationNotFound) {
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeOrganizationNotFound,
			"Organization not found", err)
	}

	return h.WriteInternalError(writer, request, err)
}
