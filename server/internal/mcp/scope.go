package mcp

import (
	"context"
	"slices"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/knowledge"
	"github.com/fclairamb/solidping/server/internal/middleware"
)

// MCP token scopes. A token bearing "mcp" can call any tool; "mcp:read"
// is restricted to non-mutating tools.
const (
	scopeMCP     = "mcp"
	scopeMCPRead = "mcp:read"
	// scopeKnowledgeWrite adds write_knowledge to an mcp:read token: the
	// scope of an AI agent's token (spec 2026-12-11-12).
	scopeKnowledgeWrite = "knowledge:write"
)

// hasScope reports whether the credential carries scope.
func hasScope(claims *auth.Claims, scope string) bool {
	return claims != nil && slices.Contains(claims.Scopes, scope)
}

// agentUser returns the service-account user of an AI agent integration
// behind claims, nil for a person.
func (h *Handler) agentUser(ctx context.Context, claims *auth.Claims) *models.User {
	if claims == nil {
		return nil
	}

	user, ok := middleware.GetUserFromContext(ctx)
	if (!ok || user == nil || user.UID != claims.UserUID) && h.dbService != nil {
		user, _ = h.dbService.GetUser(ctx, claims.UserUID)
	}

	if !user.IsAgent() {
		return nil
	}

	return user
}

// withAgentActor names the agent as the actor of what follows: actor type
// agent, its user and its integration, and the agent rules of the knowledge
// service.
func withAgentActor(ctx context.Context, user *models.User) context.Context {
	actor := audit.ActorFromContext(ctx)
	actor.Type = models.ActorTypeAgent
	actor.UserUID = user.UID
	actor.AgentIntegrationUID = *user.AgentIntegrationUID

	return knowledge.WithAgent(audit.WithActor(ctx, actor), *user.AgentIntegrationUID)
}

// hasMCPAccess decides whether a credential is allowed to use the MCP
// endpoint at all. Empty Scopes is treated as a full user session
// (back-compat for dashboard JWTs that pre-date scopes); otherwise the
// scope list must include "mcp" or "mcp:read".
func hasMCPAccess(claims *auth.Claims) bool {
	if claims == nil {
		return false
	}
	if len(claims.Scopes) == 0 {
		return true
	}
	for _, s := range claims.Scopes {
		if s == scopeMCP || s == scopeMCPRead {
			return true
		}
	}
	return false
}

// isMCPReadOnly returns true when the credential has mcp:read but not the
// broader "mcp" scope. Empty scopes (full session) are not read-only.
func isMCPReadOnly(claims *auth.Claims) bool {
	if claims == nil || len(claims.Scopes) == 0 {
		return false
	}
	hasRead := false
	for _, s := range claims.Scopes {
		if s == scopeMCP {
			return false
		}
		if s == scopeMCPRead {
			hasRead = true
		}
	}
	return hasRead
}

// mutationRoleDenial is the ROLE half of the mutation gate, next to the scope
// half above. Scope answers "was this credential minted for writing"; this
// answers "may the human behind it write at all" — the same read-only floor
// RequireOrgWrite enforces on the REST surface.
//
// It has to exist separately because MCP tool calls never pass through the
// org-scoped REST middleware: handleToolsCall invokes toolFn(ctx, orgSlug, …)
// straight into the services. Closing REST while leaving MCP open would be a
// half-fix that reads as a full one.
//
// Like RequireOrgWrite, the role comes from the MEMBERSHIP ROW rather than
// claims.Role, so demoting a member to `viewer` disarms their existing MCP
// tokens on the very next call.
//
// It returns the refusal message, or "" when the caller may proceed. Every
// unresolvable step — unknown user, unknown org, no membership — is a refusal:
// the gate fails closed.
func (h *Handler) mutationRoleDenial(ctx context.Context, orgSlug, tool string, claims *auth.Claims) string {
	required := toolRequiredWriteRole(tool)

	if h.hasOrgRole(ctx, orgSlug, required, claims) {
		return ""
	}

	return "Tool " + tool + " requires the " + string(required) + " role in this organization"
}

// hasOrgRole reports whether the human behind claims holds at least required
// in the organization, read from the membership row. A super admin always
// does; every unresolvable step is a no.
func (h *Handler) hasOrgRole(
	ctx context.Context, orgSlug string, required models.MemberRole, claims *auth.Claims,
) bool {
	if claims == nil || h.dbService == nil {
		return false
	}

	user, err := h.dbService.GetUser(ctx, claims.UserUID)
	if err != nil || user == nil {
		return false
	}

	// Super admins are always allowed, matching requireOrgRole.
	if user.SuperAdmin {
		return true
	}

	org, err := h.dbService.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil || org == nil {
		return false
	}

	member, err := h.dbService.GetMemberByUserAndOrg(ctx, user.UID, org.UID)
	if err != nil || member == nil {
		return false
	}

	return member.Role.AtLeast(required)
}
