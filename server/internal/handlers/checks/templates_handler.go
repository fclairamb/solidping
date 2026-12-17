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
		return h.writeTemplateValidation(writer, "Validation error", fieldTemplate, "Template is required, as <org>/<slug>")
	}

	check, err := h.svc.CreateCheckFromTemplate(req.Context(), orgSlug, &body)
	if err != nil {
		return h.handleCreateError(writer, req, err)
	}

	captureCheckCreated(req, derefOr(check.Type, ""))
	setCanEdit(req.Context(), &check)

	return h.WriteJSON(writer, http.StatusCreated, check)
}

// ListTemplateLinkedChecks handles GET
// /api/v1/orgs/:org/checks/:checkUid/template/linked (spec 2026-12-17-31).
func (h *Handler) ListTemplateLinkedChecks(writer http.ResponseWriter, req *http.Request) error {
	linked, err := h.svc.ListTemplateLinkedChecks(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "checkUid"))
	if err != nil {
		return h.handleCloneError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, linked)
}

// PropagateTemplate handles POST
// /api/v1/orgs/:org/checks/:checkUid/template/propagate (spec 2026-12-17-31):
// the plan with ?dryRun=true, the update otherwise.
func (h *Handler) PropagateTemplate(writer http.ResponseWriter, req *http.Request) error {
	dryRun, err := parseOptionalBoolFilter(req.URL.Query().Get("dryRun"))
	if err != nil {
		return h.writeTemplateValidation(writer, "Invalid dryRun", "dryRun", err.Error())
	}

	var body PropagateTemplateRequest
	if decodeErr := json.NewDecoder(req.Body).Decode(&body); decodeErr != nil && !errors.Is(decodeErr, io.EOF) {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	result, err := h.svc.PropagateTemplate(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "checkUid"),
		&body, dryRun != nil && *dryRun)
	if err != nil {
		return h.handleCloneError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, result)
}

// DetachTemplateLink handles DELETE
// /api/v1/orgs/:org/checks/:checkUid/template-link (spec 2026-12-17-31).
func (h *Handler) DetachTemplateLink(writer http.ResponseWriter, req *http.Request) error {
	check, err := h.svc.DetachTemplateLink(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "checkUid"))
	if err != nil {
		return h.handleCloneError(writer, req, err)
	}

	setCanEdit(req.Context(), &check)

	return h.WriteJSON(writer, http.StatusOK, check)
}

// writeTemplateError answers the refusals of the template rules. It reports
// whether err was one of them.
func (h *Handler) writeTemplateError(writer http.ResponseWriter, request *http.Request, err error) (bool, error) {
	switch {
	case errors.Is(err, ErrReservedTemplateLabel):
		return true, h.writeTemplateValidation(writer, "Reserved label", "labels."+reservedTemplateLabelOf(err), err.Error())
	case errors.Is(err, ErrTemplateCannotRun):
		return true, h.WriteErrorErr(
			writer, request, http.StatusConflict, base.ErrorCodeTemplateCannotRun, err.Error(), err)
	case errors.Is(err, ErrAlreadyTemplate):
		return true, h.WriteErrorErr(writer, request, http.StatusConflict, base.ErrorCodeConflict, err.Error(), err)
	case errors.Is(err, ErrTemplateSecret):
		return true, h.writeTemplateValidation(writer, "A template holds no secret", "config", err.Error())
	case errors.Is(err, ErrTemplateNotAllowed):
		return true, h.writeTemplateValidation(writer, "Cannot save as a template", "checkUid", err.Error())
	case errors.Is(err, ErrTemplateHasLinkedChecks):
		return true, h.WriteErrorErr(
			writer, request, http.StatusConflict, base.ErrorCodeTemplateHasLinkedChecks, err.Error(), err)
	case errors.Is(err, ErrNotTemplateLinked):
		return true, h.WriteErrorErr(writer, request, http.StatusConflict, base.ErrorCodeConflict, err.Error(), err)
	case errors.Is(err, ErrTemplateNotFound):
		return true, h.WriteErrorErr(writer, request, http.StatusNotFound, base.ErrorCodeNotFound, err.Error(), err)
	case errors.Is(err, ErrTemplateRefInvalid):
		return true, h.writeTemplateValidation(writer, "Invalid template", fieldTemplate, err.Error())
	case errors.Is(err, ErrTemplateLinkNotAllowed):
		return true, h.writeTemplateValidation(writer, "Invalid linked", fieldLinked, err.Error())
	default:
		return false, nil
	}
}

// writeTemplateValidation answers a template rule's refusal: a 400
// VALIDATION_ERROR naming the field (spec 2026-12-17-30).
func (h *Handler) writeTemplateValidation(writer http.ResponseWriter, title, field, message string) error {
	return h.WriteJSON(writer, http.StatusBadRequest, base.ValidationError{
		Title:  title,
		Code:   string(base.ErrorCodeValidationError),
		Fields: []base.ValidationErrorField{{Name: field, Message: message}},
	})
}
