package checks

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

// SaveAsTemplate handles POST /api/v1/orgs/:org/checks/:checkUid/template
// (spec 2026-12-17-30): a copy of the check, with no secret, that never runs.
func (h *Handler) SaveAsTemplate(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	identifier := httpx.Param(req, "checkUid")

	var body SaveAsTemplateRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	check, err := h.svc.SaveAsTemplate(req.Context(), orgSlug, identifier, &body)
	if err != nil {
		return h.handleCloneError(writer, req, err)
	}

	setCanEdit(req.Context(), &check)

	return h.WriteJSON(writer, http.StatusCreated, check)
}

// CreateCheckFromTemplate handles POST /api/v1/orgs/:org/checks/from-template
// (spec 2026-12-17-30).
func (h *Handler) CreateCheckFromTemplate(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")

	var body CreateFromTemplateRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	if body.Template == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: fieldTemplate, Message: "Template is required, as <org>/<slug>"},
		})
	}

	check, err := h.svc.CreateCheckFromTemplate(req.Context(), orgSlug, &body)
	if err != nil {
		return h.handleCreateError(writer, req, err)
	}

	captureCheckCreated(req, derefOr(check.Type, ""))
	setCanEdit(req.Context(), &check)

	return h.WriteJSON(writer, http.StatusCreated, check)
}

// writeTemplateError answers the refusals of the template rules. It reports
// whether err was one of them.
func (h *Handler) writeTemplateError(writer http.ResponseWriter, request *http.Request, err error) (bool, error) {
	switch {
	case errors.Is(err, ErrReservedTemplateLabel):
		return true, h.WriteValidationError(writer, "Reserved label", []base.ValidationErrorField{
			{Name: "labels." + reservedTemplateLabelOf(err), Message: err.Error()},
		})
	case errors.Is(err, ErrTemplateCannotRun):
		return true, h.WriteErrorErr(
			writer, request, http.StatusConflict, base.ErrorCodeTemplateCannotRun, err.Error(), err)
	case errors.Is(err, ErrAlreadyTemplate):
		return true, h.WriteErrorErr(writer, request, http.StatusConflict, base.ErrorCodeConflict, err.Error(), err)
	case errors.Is(err, ErrTemplateSecret):
		return true, h.WriteValidationError(writer, "A template holds no secret", []base.ValidationErrorField{
			{Name: "config", Message: err.Error()},
		})
	case errors.Is(err, ErrTemplateNotAllowed):
		return true, h.WriteValidationError(writer, "Cannot save as a template", []base.ValidationErrorField{
			{Name: "checkUid", Message: err.Error()},
		})
	case errors.Is(err, ErrTemplateNotFound):
		return true, h.WriteErrorErr(writer, request, http.StatusNotFound, base.ErrorCodeNotFound, err.Error(), err)
	case errors.Is(err, ErrTemplateRefInvalid):
		return true, h.WriteValidationError(writer, "Invalid template", []base.ValidationErrorField{
			{Name: fieldTemplate, Message: err.Error()},
		})
	case errors.Is(err, ErrTemplateLinkNotAllowed):
		return true, h.WriteValidationError(writer, "Invalid linked", []base.ValidationErrorField{
			{Name: fieldLinked, Message: err.Error()},
		})
	default:
		return false, nil
	}
}
