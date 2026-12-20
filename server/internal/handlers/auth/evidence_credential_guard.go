package auth

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
)

// Evidence tokens (spec 2026-12-16-33).
//
// A compliance collector reads the evidence of an organization on a schedule.
// Before this scope it needed an admin's full PAT, which can delete checks and
// change members. An `evidence:read` PAT inherits its owner's role like any
// PAT, but RequireAuth lets it reach only the GET routes listed below, and
// every one of them is admin-only: the token works while its creator is an
// admin of the organization, and answers 403 once they are not.
const (
	// ScopeEvidenceRead is the scope of a read-only evidence token.
	ScopeEvidenceRead = "evidence:read"
	// scopeMCPRead is the read-only MCP scope (oauth.ScopeMCPRead).
	scopeMCPRead = "mcp:read"
	// ScopeKnowledgeWrite adds write_knowledge to an `mcp:read` token: the
	// token of an AI agent (spec 2026-12-11-12). It stands only with
	// `mcp:read`, never with the full `mcp`.
	ScopeKnowledgeWrite = "knowledge:write"

	// EvidenceTokenForbiddenMessage is the 403 detail when an evidence token
	// is presented to a route outside its allowlist.
	EvidenceTokenForbiddenMessage = "This token can only read the evidence API"
	// EvidenceTokenOwnerMessage is the 403 detail when the creator of an
	// evidence token is no longer an admin of its organization.
	EvidenceTokenOwnerMessage = "This token works while its creator is an admin of the organization"

	// Route patterns of the evidence API, as chi resolves them.
	EvidencePatternIndex        = "/api/v1/orgs/{org}/evidence"
	EvidencePatternInventory    = "/api/v1/orgs/{org}/evidence/inventory"
	EvidencePatternIncidents    = "/api/v1/orgs/{org}/evidence/incidents"
	EvidencePatternChanges      = "/api/v1/orgs/{org}/evidence/changes"
	EvidencePatternAvailability = "/api/v1/orgs/{org}/evidence/availability"
	EvidencePatternAccessReview = "/api/v1/orgs/{org}/access-review"
	EvidencePatternEvents       = "/api/v1/orgs/{org}/events"
	EvidencePatternEventsExport = "/api/v1/orgs/{org}/events/export"
	EvidencePatternCoverage     = "/api/v1/orgs/{org}/monitoring-coverage"
	EvidencePatternPack         = "/api/v1/orgs/{org}/evidence-pack"
)

var (
	// ErrInvalidScope is returned when a PAT is requested with a scope this
	// server does not know, or with a combination it refuses.
	ErrInvalidScope = errors.New("invalid token scope")
	// ErrEvidenceTokenForbidden is returned when a caller who is not an admin
	// of the organization asks for an evidence token.
	ErrEvidenceTokenForbidden = errors.New("only an admin or owner of the organization can create an evidence token")
)

// knownPATScopes are the scopes a PAT may be created with.
//
//nolint:gochecknoglobals // Effectively a constant table; Go has no const slices.
var knownPATScopes = []string{scopeMCPFull, scopeMCPRead, ScopeEvidenceRead, ScopeKnowledgeWrite}

// ValidatePATScopes checks the scopes of a new PAT: each must be known, and
// `evidence:read` stands alone. An empty list is a full-access PAT.
func ValidatePATScopes(scopes []string) error {
	for _, scope := range scopes {
		if !slices.Contains(knownPATScopes, scope) {
			return fmt.Errorf("%w: unknown scope %q", ErrInvalidScope, scope)
		}
	}

	if slices.Contains(scopes, ScopeEvidenceRead) && len(scopes) != 1 {
		return fmt.Errorf("%w: %s cannot be combined with another scope", ErrInvalidScope, ScopeEvidenceRead)
	}

	if slices.Contains(scopes, ScopeKnowledgeWrite) &&
		(!slices.Contains(scopes, scopeMCPRead) || slices.Contains(scopes, scopeMCPFull)) {
		return fmt.Errorf("%w: %s goes with %s only", ErrInvalidScope, ScopeKnowledgeWrite, scopeMCPRead)
	}

	return nil
}

// IsEvidenceScopes reports whether a scope list is exactly `evidence:read`.
func IsEvidenceScopes(scopes []string) bool {
	return len(scopes) == 1 && scopes[0] == ScopeEvidenceRead
}

// IsEvidenceCredential reports whether these claims come from an evidence
// token: a PAT whose scopes are exactly `evidence:read`. The PAT flag is an
// unexported field, so no signed JWT can claim to be one.
func (c *Claims) IsEvidenceCredential() bool {
	return c.IsPAT() && IsEvidenceScopes(c.Scopes) && len(c.Audience) == 0 && c.ClientID == ""
}

// IsNarrowCredential reports whether these claims are narrower than their
// owner's dashboard role: an MCP credential or an evidence token. The places
// that hand out or act with the user's full identity outside RequireAuth (the
// realtime socket, feedback attribution, OAuth consent) refuse both.
func (c *Claims) IsNarrowCredential() bool {
	return c.IsMCPCredential() || c.IsEvidenceCredential()
}

// evidenceAllowedRoutes is an ALLOWLIST of GET route patterns: an evidence
// token reaches nothing else.
//
//nolint:gochecknoglobals // Effectively a constant table; Go has no const slices.
var evidenceAllowedRoutes = []string{
	EvidencePatternIndex,
	EvidencePatternInventory,
	EvidencePatternIncidents,
	EvidencePatternChanges,
	EvidencePatternAvailability,
	EvidencePatternAccessReview,
	EvidencePatternEvents,
	EvidencePatternEventsExport,
	EvidencePatternCoverage,
	EvidencePatternPack,
}

// IsEvidenceRouteAllowed reports whether an evidence token may perform this
// request. routePattern is chi's resolved pattern (httpx.RoutePattern).
func IsEvidenceRouteAllowed(method, routePattern string) bool {
	return method == http.MethodGet && slices.Contains(evidenceAllowedRoutes, routePattern)
}

// EvidenceAllowedRoutes returns the allowlist as (method, pattern) pairs, for
// the route-table test in internal/app.
func EvidenceAllowedRoutes() [][2]string {
	out := make([][2]string, 0, len(evidenceAllowedRoutes))
	for _, pattern := range evidenceAllowedRoutes {
		out = append(out, [2]string{http.MethodGet, pattern})
	}

	return out
}
