package mcp

import (
	"context"
	"encoding/json"
	"net/http"
)

func (h *Handler) getResourceDefinitions() []ResourceDefinition {
	return []ResourceDefinition{
		{
			URI:         uriOrganization,
			Name:        "Organization",
			Description: "Current organization metadata (slug, name).",
			MimeType:    mimeTypeJSON,
		},
		{
			URI:         uriRegions,
			Name:        "Regions",
			Description: "Available monitoring regions.",
			MimeType:    mimeTypeJSON,
		},
	}
}

// handleResourceTemplatesList lists the parameterized resources: the
// effective context of a check (spec 2026-12-11-11).
func (h *Handler) handleResourceTemplatesList(req *Request) (*Response, int) {
	resp := successResponse(req.ID, ResourceTemplatesListResult{ResourceTemplates: []ResourceTemplate{{
		URITemplate: uriCheckContextTemplate,
		Name:        "Check ops context",
		Description: "What the operators wrote about a check, its groups and the organization, " +
			"assembled as for get_ops_context.",
		MimeType: mimeTypeJSON,
	}}})

	return &resp, http.StatusOK
}

func (h *Handler) handleResourcesList(req *Request) (*Response, int) {
	resp := successResponse(req.ID, ResourcesListResult{Resources: h.getResourceDefinitions()})
	return &resp, http.StatusOK
}

func (h *Handler) handleResourcesRead(
	ctx context.Context, req *Request, orgSlug string,
) (*Response, int) {
	var params ResourceReadParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		resp := errorResponse(req.ID, CodeInvalidParams, "Invalid params")
		return &resp, http.StatusOK
	}

	switch params.URI {
	case uriOrganization:
		return h.readOrganizationResource(ctx, req, orgSlug)
	case uriRegions:
		return h.readRegionsResource(ctx, req, orgSlug)
	default:
		if checkUID := checkContextResourceUID(params.URI, orgSlug); checkUID != "" {
			return h.readCheckContextResource(ctx, req, params.URI, orgSlug, checkUID)
		}

		resp := errorResponse(req.ID, CodeNotFound, "Resource not found: "+params.URI)
		return &resp, http.StatusOK
	}
}

func (h *Handler) readOrganizationResource(
	ctx context.Context, req *Request, orgSlug string,
) (*Response, int) {
	org, err := h.dbService.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		resp := errorResponse(req.ID, CodeNotFound, "Organization not found")
		return &resp, http.StatusOK
	}

	data, errMarshal := json.Marshal(map[string]string{
		schemaKeySlug: org.Slug,
		schemaKeyName: org.Name,
	})
	if errMarshal != nil {
		resp := errorResponse(req.ID, CodeInternalError, "Failed to marshal organization")
		return &resp, http.StatusOK
	}

	resp := successResponse(req.ID, ResourceReadResult{
		Contents: []ResourceContent{
			{URI: uriOrganization, MimeType: mimeTypeJSON, Text: string(data)},
		},
	})
	return &resp, http.StatusOK
}

func (h *Handler) readRegionsResource(
	ctx context.Context, req *Request, orgSlug string,
) (*Response, int) {
	result, err := h.regionsSvc.ListOrgRegions(ctx, orgSlug)
	if err != nil {
		resp := errorResponse(req.ID, CodeInternalError, "Failed to list regions")
		return &resp, http.StatusOK
	}

	data, errMarshal := json.Marshal(result)
	if errMarshal != nil {
		resp := errorResponse(req.ID, CodeInternalError, "Failed to marshal regions")
		return &resp, http.StatusOK
	}

	resp := successResponse(req.ID, ResourceReadResult{
		Contents: []ResourceContent{
			{URI: uriRegions, MimeType: mimeTypeJSON, Text: string(data)},
		},
	})
	return &resp, http.StatusOK
}
