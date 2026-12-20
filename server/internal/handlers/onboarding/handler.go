package onboarding

import (
	"errors"
	"net/http"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/middleware"
)

// Handler serves the onboarding progress.
type Handler struct {
	base.HandlerBase
	svc *Service
}

// NewHandler creates the onboarding handler.
func NewHandler(service *Service, cfg *config.Config) *Handler {
	return &Handler{
		HandlerBase: base.NewHandlerBase(cfg),
		svc:         service,
	}
}

// GetProgress handles GET /api/v1/orgs/:org/onboarding, for any member.
func (h *Handler) GetProgress(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := middleware.GetClaimsFromContext(req.Context())
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	// Same gate as listing the invitations (claims.HasOrgRole), so the answer
	// never tells a plain member more than the invitations list would.
	canSeeInvitations := claims.HasOrgRole(models.MemberRoleAdmin)

	progress, err := h.svc.GetProgress(req.Context(), httpx.Param(req, "org"), canSeeInvitations)
	if err != nil {
		if errors.Is(err, ErrOrganizationNotFound) {
			return h.WriteErrorErr(
				writer, req, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
		}

		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, progress)
}
