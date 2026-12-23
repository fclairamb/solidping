package auth

import (
	"context"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// OrgAccessDenial classifies the outcome of an org-access authorization check
// so each transport can map it to its own signal (a REST HTTP status vs. a
// WebSocket close code).
type OrgAccessDenial int

const (
	// OrgAccessGranted means the user may access the organization.
	OrgAccessGranted OrgAccessDenial = iota
	// OrgAccessOrgNotFound means the organization slug does not resolve. It is
	// answered to every authenticated caller, member or not: whether an org
	// exists is not a secret (the public login and membership-request routes
	// already say it), and the dashboard needs it to tell "this org doesn't
	// exist" from "you don't have access to it" (solidping-business#150).
	OrgAccessOrgNotFound
	// OrgAccessDenied means the user is authenticated but not authorized for
	// this org (token scoped to a different org, or not a member).
	OrgAccessDenied
)

// AuthorizeOrgMember is the single source of truth for whether an authenticated
// user may access an organization's resources. The REST middleware
// (middleware.RequireOrgAccess) calls it directly; the realtime WebSocket
// handshake (realtimews.authorizeOrg) and middleware.StatusPageMemberGrant call
// it through AuthorizeOrgAccess, so the surfaces cannot drift — the
// cross-tenant leak fixed by spec 2026-07-15-01 existed precisely because REST
// had no such check while the WS had its own hand-maintained copy.
//
// The rule is token-scope equality PLUS membership:
//
//   - A super admin may access any org. Both the claims and the loaded user row
//     must say so: a right revoked after the token was minted stops counting on
//     the next request, and the caller is then judged as an ordinary user.
//   - Anyone else's access token must be scoped to the org it is accessing
//     (claims.OrgSlug == orgSlug). The dashboard therefore re-mints the token
//     (switch-org) when navigating between orgs so claims.OrgSlug tracks the
//     URL.
//   - A DB-only super-admin (user.SuperAdmin) skips the membership check but
//     NOT the token-scope check — a DB super-admin whose token is scoped
//     elsewhere is still denied, matching the historical REST behavior.
//   - Everyone else must be a member of the org.
//
// The membership that granted the access is returned, nil for a super admin.
// claims.Role is only the role at the time the token was minted (or the PAT
// cached): a caller that lets handlers gate on it (Claims.HasOrgRole) must
// first replace it with the role of this membership, as RequireOrgAccess does,
// or a demoted admin keeps the admin surfaces until the token expires
// (GHSA-99px-gffg-hq45).
//
// The org is loaded first, so a slug that resolves to nothing is not-found for
// everyone, whatever the token is scoped to. Org existence is deliberately not
// hidden (solidping-business#150): `/orgs/:org/login` and
// `POST /auth/membership-requests` already reveal it, and the dashboard uses
// the distinction to send a user away from a missing org but offer a
// membership request for an existing one. Only the org's DATA is protected,
// by the token-scope and membership checks that follow.
func AuthorizeOrgMember(
	ctx context.Context,
	dbService db.Service,
	claims *Claims,
	user *models.User,
	orgSlug string,
) (*models.Organization, *models.OrganizationMember, OrgAccessDenial) {
	org := ResolvedOrgFromContext(ctx, orgSlug)
	if org == nil {
		loaded, err := dbService.GetOrganizationBySlug(ctx, orgSlug)
		if err != nil {
			return nil, nil, OrgAccessOrgNotFound
		}

		org = loaded
	}

	// Token-scope gate (only a super admin by claim AND by row crosses orgs).
	crossesOrgs := claims.IsSuperAdmin() && user.SuperAdmin
	if !crossesOrgs && claims.OrgSlug != orgSlug {
		return nil, nil, OrgAccessDenied
	}

	// Super admins skip the membership check.
	if user.SuperAdmin {
		return org, nil, OrgAccessGranted
	}

	member, err := dbService.GetMemberByUserAndOrg(ctx, user.UID, org.UID)
	if err != nil {
		return nil, nil, OrgAccessDenied
	}

	return org, member, OrgAccessGranted
}

// AuthorizeOrgAccess is AuthorizeOrgMember for the callers that only need to
// know whether the user may access the organization, not with which role.
func AuthorizeOrgAccess(
	ctx context.Context,
	dbService db.Service,
	claims *Claims,
	user *models.User,
	orgSlug string,
) (*models.Organization, OrgAccessDenial) {
	org, _, denial := AuthorizeOrgMember(ctx, dbService, claims, user, orgSlug)

	return org, denial
}

// resolvedOrgContextKey memoizes an organization already loaded by slug earlier
// in the request. It is a pure optimization with no authorization meaning.
type resolvedOrgContextKey struct{}

// WithResolvedOrg memoizes an organization loaded by slug on the request
// context. middleware.OrgSlugRedirect has to resolve the :org slug before the
// auth chain runs (to decide whether the request is hitting a renamed org's
// previous slug); memoizing the result keeps AuthorizeOrgAccess from repeating
// the very same query one middleware later.
//
// The memo is per-request and keyed by slug, so it can never serve a different
// organization than a fresh lookup would have.
func WithResolvedOrg(ctx context.Context, org *models.Organization) context.Context {
	if org == nil {
		return ctx
	}

	return context.WithValue(ctx, resolvedOrgContextKey{}, org)
}

// ResolvedOrgFromContext returns the memoized organization when it matches the
// requested slug, or nil when the caller must query the database.
func ResolvedOrgFromContext(ctx context.Context, slug string) *models.Organization {
	org, ok := ctx.Value(resolvedOrgContextKey{}).(*models.Organization)
	if !ok || org == nil || org.Slug != slug {
		return nil
	}

	return org
}
