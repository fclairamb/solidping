package checks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	mw "github.com/fclairamb/solidping/server/internal/middleware"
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

	if body.Template == "" && !hasDocument(body.Document) {
		return h.writeTemplateValidation(writer, "Validation error", fieldTemplate,
			"Template is required, as <org>/<slug> or a URL with its document")
	}

	check, err := h.svc.CreateCheckFromTemplate(h.discoveryCtx(req.Context(), req), orgSlug, &body)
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

	result, err := h.svc.PropagateTemplate(
		h.discoveryCtx(req.Context(), req), httpx.Param(req, "org"), httpx.Param(req, "checkUid"),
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
		return h.writeTemplateShareError(writer, request, err)
	}
}

// writeTemplateShareError answers the refusals of template sharing (spec
// 2026-12-17-32). It reports whether err was one of them.
func (h *Handler) writeTemplateShareError(writer http.ResponseWriter, request *http.Request, err error) (bool, error) {
	switch {
	case errors.Is(err, ErrTemplateSharingDisabled):
		return true, h.WriteErrorErr(
			writer, request, http.StatusForbidden, base.ErrorCodeTemplateSharingDisabled, err.Error(), err)
	case errors.Is(err, ErrTemplateListedNeedsSuperAdmin):
		return true, h.WriteErrorErr(writer, request, http.StatusForbidden, base.ErrorCodeForbidden, err.Error(), err)
	case errors.Is(err, ErrNotATemplate):
		return true, h.WriteErrorErr(writer, request, http.StatusConflict, base.ErrorCodeConflict, err.Error(), err)
	case errors.Is(err, ErrTemplateVisibilityInvalid):
		return true, h.writeTemplateValidation(writer, "Invalid visibility", fieldVisibility, err.Error())
	case errors.Is(err, ErrTemplateListedNeedsAllowedHosts):
		return true, h.writeTemplateValidation(writer, "Allowed hosts required", fieldVisibility, err.Error())
	case errors.Is(err, ErrTemplateHashMismatch):
		return true, h.writeTemplateValidation(writer, "Hash mismatch", fieldHash, err.Error())
	case errors.Is(err, ErrTemplateDocumentRequired):
		return true, h.writeTemplateValidation(writer, "Document required", fieldDocument, err.Error())
	case errors.Is(err, ErrTemplateDocumentInvalid):
		return true, h.writeTemplateValidation(writer, "Not a template document", fieldDocument, err.Error())
	case errors.Is(err, ErrTemplateURLInvalid), errors.Is(err, ErrTemplateFetchDenied),
		errors.Is(err, ErrTemplateFetchUnreachable), errors.Is(err, ErrTemplateFetchTooLarge),
		errors.Is(err, ErrTemplateSourceRequired):
		return true, h.writeTemplateValidation(writer, "Cannot read the template", fieldSource, err.Error())
	default:
		return false, nil
	}
}

// SetTemplateVisibility handles PUT
// /api/v1/orgs/:org/checks/:checkUid/template/visibility (spec 2026-12-17-32):
// organization admin; `listed` needs a super admin.
func (h *Handler) SetTemplateVisibility(writer http.ResponseWriter, req *http.Request) error {
	var body SetTemplateVisibilityRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	check, err := h.svc.SetTemplateVisibility(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "checkUid"),
		body.Visibility, isSuperAdminCaller(req.Context()))
	if err != nil {
		return h.handleCloneError(writer, req, err)
	}

	setCanEdit(req.Context(), &check)

	return h.WriteJSON(writer, http.StatusOK, check)
}

// isSuperAdminCaller reports a super admin acting as themselves: an
// impersonation never carries super-admin rights.
func isSuperAdminCaller(ctx context.Context) bool {
	user, ok := mw.GetUserFromContext(ctx)
	if !ok || user == nil || !user.SuperAdmin {
		return false
	}

	_, impersonating := mw.GetImpersonatorFromContext(ctx)

	return !impersonating
}

// sharedTemplateCacheControl lets a public template read be cached a minute.
const sharedTemplateCacheControl = "public, max-age=60"

// GetSharedTemplate handles GET /api/v1/orgs/:org/check-templates/:slug, the
// public read of a template shared by link (spec 2026-12-17-32). No auth.
func (h *Handler) GetSharedTemplate(writer http.ResponseWriter, req *http.Request) error {
	document, err := h.svc.SharedTemplateDocument(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "slug"))
	if err != nil {
		return h.writeSharedTemplateError(writer, req, err)
	}

	writer.Header().Set("Cache-Control", sharedTemplateCacheControl)

	return writeDocument(writer, document)
}

// ListSharedTemplates handles GET /api/v1/check-templates: the listed
// templates of this instance. No auth.
func (h *Handler) ListSharedTemplates(writer http.ResponseWriter, req *http.Request) error {
	query := req.URL.Query()

	limit := 0
	if raw := query.Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			return h.writeTemplateValidation(writer, "Invalid limit", "limit", "limit must be a positive integer")
		}

		limit = parsed
	}

	list, err := h.svc.ListSharedTemplates(req.Context(), SharedTemplateListOptions{
		Query: query.Get("q"), Type: query.Get("type"), Limit: limit,
	})
	if err != nil {
		return h.writeSharedTemplateError(writer, req, err)
	}

	writer.Header().Set("Cache-Control", sharedTemplateCacheControl)

	return h.WriteJSON(writer, http.StatusOK, map[string]any{"data": list})
}

// writeSharedTemplateError answers the public reads: the same 404 for
// anything that is not a shared template, and for everything when sharing is
// off.
func (h *Handler) writeSharedTemplateError(writer http.ResponseWriter, req *http.Request, err error) error {
	if errors.Is(err, ErrTemplateNotFound) {
		return h.WriteErrorErr(writer, req, http.StatusNotFound, base.ErrorCodeNotFound, ErrTemplateNotFound.Error(), err)
	}

	return h.WriteInternalError(writer, req, err)
}

// DownloadTemplateDocument handles GET
// /api/v1/orgs/:org/checks/:checkUid/template/document (spec 2026-12-17-32):
// the template as a file, for any member, whatever its visibility.
func (h *Handler) DownloadTemplateDocument(writer http.ResponseWriter, req *http.Request) error {
	document, slug, err := h.svc.TemplateDocument(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "checkUid"))
	if err != nil {
		return h.handleCloneError(writer, req, err)
	}

	writer.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, slug+".template.json"))

	return writeDocument(writer, document)
}

// ResolveTemplate handles POST /api/v1/orgs/:org/check-templates/resolve
// (spec 2026-12-17-32): a template read for review. It creates nothing.
func (h *Handler) ResolveTemplate(writer http.ResponseWriter, req *http.Request) error {
	var body ResolveTemplateRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	resolved, err := h.svc.ResolveTemplate(req.Context(), httpx.Param(req, "org"), &body)
	if err != nil {
		return h.handleCloneError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resolved)
}

func writeDocument(writer http.ResponseWriter, document []byte) error {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(http.StatusOK)

	if _, err := writer.Write(document); err != nil {
		return fmt.Errorf("write template document: %w", err)
	}

	return nil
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
