---
model: opus
effort: high
pr: own
automerge: false
---

# A demoted admin keeps the admin role on org routes until the token expires

## Problem

From security advisory GHSA-99px-gffg-hq45.

**Severity:** reported High. The window is bounded: the access token lifetime (1 h by default, `config.go:2876`), or 5 minutes for a PAT (`pat_cache.go:15`). What can be done inside it is permanent.

**Who can trigger it:** a member of the organization who was an `admin` or `owner`, was demoted, and still holds a credential validated before the demotion.

**The flaw.** `RequireOrgAccess` (`server/internal/middleware/auth.go:537`) calls `AuthorizeOrgAccess` (`server/internal/handlers/auth/orgaccess.go:60`). That function loads the live membership row (`orgaccess.go:87`) and throws it away. The claims on the request keep the role the token was minted with. Neither demotion path revokes the access token or evicts the PAT cache: `UpdateMember` (`handlers/members/service.go`) and `changeMemberRole` (`handlers/auth/oidc_groups.go`).

`RequireOrgWrite`, `RequireOrgAdmin` and `RequireOrgOwner` read the membership row, so they are right. The gates written in handlers call `claims.HasOrgRole` (`handlers/auth/service.go:358`), so they are stale:

| Gate | Where | Effect after a demotion |
|---|---|---|
| Invitations | `handlers/auth/handler.go:1118,1164,1185` | create, list, revoke, including an invitation with the `admin` role |
| Membership requests | `handlers/auth/membership_requests_handler.go:100,130,172` | list, approve (as `admin` too), reject |
| Org settings | `handlers/auth/handler.go:1261,1282` | read and change |
| Audit retention, owner only | `handlers/auth/handler.go:1298` | a demoted owner can still shorten the trail |
| Org knowledge | `handlers/knowledge/handler.go:34` | write the organization's own entries |
| Discovery | `handlers/discovery/handler.go:37` | the admin-only discovery routes |
| Entitlements | `handlers/entitlements/handler.go:154` | the signed upgrade URL of `GET`, and writes unless the operator turned admin writes off (on by default, `handler.go:524`) |
| Onboarding | `handlers/onboarding/handler.go:37` | invitation progress |

The invitation gate is the serious one. The invitation outlives the window, so an admin demoted to `user` can get a permanent `admin` membership back through another address. An admin demoted to `viewer` is stopped on writes by `RequireOrgWrite`, but keeps the admin-only reads.

**Same root cause, not in the advisory.** `AuthorizeOrgAccess` also trusts the `superadmin` role of the claims alone (`orgaccess.go:78,83`). A super admin whose right was revoked, for example by the OIDC group sync (`oidc_groups.go:258`), still gets access to every organization until the token expires. Writes are stopped by the live gates (no membership row), reads are not, and the realtime handshake (`handlers/realtimews/handshake.go`) uses the same function.

**What the advisory gets slightly wrong:**
- It says the invitation needs an address without an account. An existing account that is not yet a member works too, signed in as itself (`AcceptInvite`, `handlers/auth/service.go:4699`).
- It keeps the super-admin claim as it is. The case above shows that it must be checked too.

## Proposal

1. `server/internal/handlers/auth/orgaccess.go`: move the rule to a function that also returns the membership it loaded, for example `AuthorizeOrgMember(...) (*models.Organization, *models.OrganizationMember, OrgAccessDenial)`. The membership is nil for a super admin. `AuthorizeOrgAccess` stays as a thin wrapper, so the realtime handshake and `StatusPageMemberGrant` (`middleware/statuspagemember.go`) keep their signature and share the rule.
2. In the same function, a caller is a super admin across organizations only when the claims say so **and** the loaded user row still has `SuperAdmin`. The rest does not change: a super admin by database row only, with a token scoped to another org, is still denied.
3. `server/internal/middleware/auth.go`, `RequireOrgAccess`: when a membership was returned, put a **copy** of the claims on the context, with `Role` set to the live `member.Role`. Never write to the claims in place. Without a membership (a super admin), leave the claims alone. No extra query: the row is already loaded.
4. Keep every `HasOrgRole` call. They become correct on every route behind `RequireOrgAccess`, a promotion included, which now applies at once.
5. Update the comment of `AuthorizeOrgAccess` (`orgaccess.go:35-57`): it says that handlers trust `claims.Role` as minted.

Out of scope: revoking access tokens on demotion, and pending invitations created before the demotion.

## Tests

All use a token minted **before** the role change. Each refusal has its positive control: the same request with the same token succeeds before the change.

- `server/internal/middleware/orgaccess_rest_test.go`, real `RequireAuth` then `RequireOrgAccess` chain, with a handler that reports the role on the context:
  - admin demoted to `user`, then to `viewer`: the handler sees the live role. Fails before the fix.
  - `user` promoted to `admin`: the handler sees `admin`.
  - the same demotion with a PAT already in the cache.
  - an unchanged admin still sees `admin`.
  - the original claims value is not modified.
- `server/internal/handlers/auth/orgaccess_test.go`, new rows of the matrix:
  - `superadmin` claims with a user row that is no longer super admin, not a member: denied on its own token's org and on another one. Fails before the fix.
  - the same user, member of the token's org: granted there, with the membership returned.
  - a real super admin still crosses organizations.
- `server/internal/app`, a new route test on the real route table (SQLite), after demoting an admin to `user`:
  - `POST /orgs/:org/invitations` with the `admin` role: 403, and no invitation is stored.
  - `POST /orgs/:org/membership-requests/:uid/approve`: 403, and the request is still pending.
  - `PATCH /orgs/:org/settings`: 403, and nothing changed.
  - an organization-level knowledge write: refused.
  - `GET /orgs/:org/entitlements`: 200 without the upgrade URL. `PATCH`: 403, with admin writes on.
  - admin demoted to `viewer`: `GET` on settings, invitations and membership requests: 403.
  - owner demoted to `admin`: a settings change without `auditRetentionDays` passes, one with it gets 403.
- `server/internal/handlers/realtimews`: a revoked super admin who is not a member is closed with the forbidden code.

## To verify

- Tests or fixtures that build `superadmin` claims for a user row without `SuperAdmin`: fix the fixture, do not relax step 2.
- An impersonation token carries the target's own role (`impersonate.go`), so step 3 only refreshes it. Confirm that `ImpersonatedBy` and every other claim survive the copy.
