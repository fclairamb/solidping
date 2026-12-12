---
model: opus
effort: low
---

# A PAT bound to one organization can download the owner's personal data from every organization

## Problem

Found by the security scan of 2026-12-12 (finding BF2).

Severity: Low. Who can trigger it: the holder of a personal access token (PAT), whoever it was given to or leaked to. A PAT is bound to the one organization it was created in (spec 2026-10-28-01, `server/internal/handlers/auth/pat_guard.go:26-38`).

- `GET /api/v1/auth/me/export` (new in #1359, `server/internal/app/server.go:902`) is registered on `rootAuthProtected`, which accepts PATs.
- `IsPATAllowed` lets every `GET` through (`pat_guard.go:86-90`). #1359 added the mutating sibling `DELETE /auth/me` to `patForbiddenRoutes` (`pat_guard.go:76-78`), but the export was left out.
- `ExportAccount` (`server/internal/handlers/auth/account_export.go`) ignores the PAT's org binding. For every membership of the owner it returns:
  - the notification contact values (phone numbers, email addresses, chat ids) from `exportMemberships`;
  - the identity-provider subject ids;
  - the signup attribution and the preferences.
- None of the contacts of another org are reachable with that PAT otherwise: `/orgs/:org/...` routes require `claims.OrgSlug == :org` (`AuthorizeOrgAccess`).
- `GET /auth/me` already lists the owner's organizations and roles to a PAT. The new data is the contacts, the provider ids and the attribution.
- Impact: personal data of the owner leaks beyond the org the token was scoped to, for example to a CI system or a contractor given an org-A token. Nothing of another user is exposed.

## Proposal

1. Add `{http.MethodGet, ImpersonationPathMeExport}` to `patForbiddenRoutes` in `server/internal/handlers/auth/pat_guard.go`, with a comment that the export spans every org of the account. Add the constant next to `ImpersonationPathMe` in `impersonation_guard.go:14`.
2. Leave the impersonation guard alone unless the To verify item says otherwise: an impersonating super admin already reads this data.
3. Make sure the route-table test that proves every `patForbiddenRoutes` entry names a real route (`PATForbiddenRoutes`) covers the new entry.

## Tests

- `server/internal/handlers/auth` (next to the existing PAT guard tests): `IsPATAllowed(GET, "/api/v1/auth/me/export")` is false. A request with a PAT gets 403 `PAT_FORBIDDEN`. This test fails before the fix.
- Positive controls:
  - The same request with a dashboard session gets 200 and the export body.
  - `GET /api/v1/auth/me` with a PAT still gets 200, so the CLI keeps working.
- The internal/app route-table test passes with the new entry.

## To verify

- Whether the CLI (`server/pkg/cli`) or any documented automation calls `/auth/me/export` with a PAT. If one does, it must sign in first. Note it in the CHANGELOG.
- Whether impersonation sessions should also be refused on the export. Recommended: no, because the super admin already has access.
