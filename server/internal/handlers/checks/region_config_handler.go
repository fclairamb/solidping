package checks

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/regions"
)

// regionConfigRegionsField is the field a malformed region list is reported on.
const regionConfigRegionsField = "regions"

// GetRegionConfig handles GET /api/v1/system/regions (super admin, spec
// 2026-12-14-01): the cloud region list and the system default regions.
func (h *Handler) GetRegionConfig(writer http.ResponseWriter, req *http.Request) error {
	config, err := h.svc.GetRegionConfig(req.Context())
	if err != nil {
		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, config)
}

// SetRegionConfig handles PUT /api/v1/system/regions (super admin).
func (h *Handler) SetRegionConfig(writer http.ResponseWriter, req *http.Request) error {
	var body RegionConfig
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: "body", Message: "Invalid JSON format"},
		})
	}

	config, err := h.svc.SetRegionConfig(req.Context(), &body)
	if err != nil {
		switch {
		case errors.Is(err, ErrRegionInUse):
			return h.WriteErrorErr(writer, req, http.StatusConflict, base.ErrorCodeConflict, err.Error(), err)
		case errors.Is(err, regions.ErrUnknownRegion):
			return h.WriteValidationError(writer, err.Error(), []base.ValidationErrorField{
				{Name: "defaultRegions", Message: err.Error()},
			})
		case errors.Is(err, regions.ErrNoRegions),
			errors.Is(err, regions.ErrInvalidCloudRegionSlug),
			errors.Is(err, regions.ErrDuplicateRegionSlug):
			return h.WriteValidationError(writer, err.Error(), []base.ValidationErrorField{
				{Name: regionConfigRegionsField, Message: err.Error()},
			})
		}

		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, config)
}
