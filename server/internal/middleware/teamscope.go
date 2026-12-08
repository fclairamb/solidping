package middleware

import (
	"net/http"

	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/teamaccess"
)

// RequireOrgWriteOrTeam is RequireOrgWrite for the routes where a team right
// can stand in for the user role (spec 2026-12-08-03): the checks and check
// groups a viewer's team has the edit right on.
//
// It resolves the caller's teamaccess.Scope and puts it in the request
// context, on reads too (the handlers answer `canEdit` from it). On a write:
//
//   - a member with the user role or above, a super admin and a trusted
//     service pass with an unrestricted scope, exactly as RequireOrgWrite;
//   - a viewer whose teams grant no edit right is refused with the same answer
//     RequireOrgWrite gives, so the route table proof still recognizes the
//     gate;
//   - a viewer whose teams do grant one passes with a restricted scope, and
//     the handler then checks the object it changes against that scope.
//
// Every route registered behind it must check the scope on the object. The
// routes that do are listed in internal/app (orgTeamGroup), next to the proof
// that walks them.
//
// Must be used after RequireAuth and RequireOrgAccess.
func (m *AuthMiddleware) RequireOrgWriteOrTeam(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(writer http.ResponseWriter, req *http.Request) error {
		ctx := req.Context()

		isRead := req.Method == http.MethodGet || req.Method == http.MethodHead || req.Method == http.MethodOptions

		if isServiceAuthorized(ctx) {
			return next(writer, req.WithContext(teamaccess.WithScope(ctx, teamaccess.Full())))
		}

		user, userOK := GetUserFromContext(ctx)
		if !userOK {
			if isRead {
				return next(writer, req)
			}

			return m.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
		}

		if user.SuperAdmin {
			return next(writer, req.WithContext(teamaccess.WithScope(ctx, teamaccess.Full())))
		}

		org, orgOK := GetOrganizationFromContext(ctx)
		if !orgOK {
			return m.WriteError(writer, http.StatusForbidden, base.ErrorCodeForbidden, "Organization context missing")
		}

		member, err := m.dbService.GetMemberByUserAndOrg(ctx, user.UID, org.UID)
		if err != nil {
			if isRead {
				return next(writer, req.WithContext(teamaccess.WithScope(ctx, teamaccess.None())))
			}

			return m.WriteError(writer, http.StatusForbidden, base.ErrorCodeForbidden, ViewerWriteMessage)
		}

		scope, err := teamaccess.Resolve(ctx, m.dbService, org.UID, user.UID, member.Role)
		if err != nil {
			return m.WriteInternalError(writer, req, err)
		}

		if !isRead && !scope.Any() {
			return m.WriteError(writer, http.StatusForbidden, base.ErrorCodeForbidden, ViewerWriteMessage)
		}

		return next(writer, req.WithContext(teamaccess.WithScope(ctx, scope)))
	}
}
