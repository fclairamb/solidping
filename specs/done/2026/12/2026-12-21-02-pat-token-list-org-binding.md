---
model: opus
effort: medium
---

# An org-bound PAT lists, and can revoke, its owner's sessions and tokens in every other org

## Problem

Found by the security scan of 2026-12-21 (finding N2).

Severity: Low. Who can trigger it: whoever holds a personal access token of a user, for example a CI token bound to org A that leaked. No other access is needed.

- A PAT is bound to one organization: `AuthorizeOrgAccess` refuses every other org. The PAT guard (`server/internal/handlers/auth/pat_guard.go:75-120`) also refuses the account routes that would step out of that binding. One of them is a read: `GET /auth/me/export`, "a read that steps out of the binding" (`pat_guard.go:115-119`).
- `GET /api/v1/auth/tokens` (`server/internal/app/server.go:958`) is not in that list. `IsPATAllowed` lets every other GET through (`pat_guard.go:125`).
- `GetAllUserTokens` (`handler.go:415-431`, `service.go:2509-2556`) lists every live token of the user, in every org. That covers sessions, PATs and OAuth grants. Each one comes with its org slug, its name, its dates, and `createdWith`: the IP address and user agent it was created from (`tokenToInfo`, `service.go:2099-2127`).
- `DELETE /api/v1/auth/tokens/:tokenUid` (`server.go:968`) is allowed to a PAT on purpose: dropping credentials is not an escalation. `RevokeToken` (`service.go:2341-2354`) only checks that the token belongs to the same user, not to the PAT's org.
- Impact, from a PAT bound to org A:
  - It reads where and from what its owner signs in, across all their orgs. That is reconnaissance for a wider takeover.
  - Combined with the listing, it can revoke the owner's sessions and PATs in org B. That signs the owner out everywhere and breaks the CI of other orgs. It can repeat this as long as the PAT lives.
- The org list alone is already readable through `GET /auth/me`. What is new here is the session metadata and the revocation of other orgs' credentials.

## Proposal

1. When the caller is a PAT (`claims.IsPAT()`), `GetAllUserTokens` returns only the tokens bound to the PAT's org: same `organization_uid` as the org of `claims.OrgSlug`. Filter in the handler or the service; a session keeps the full list.
2. When the caller is a PAT, `RevokeToken` refuses a token bound to another org, or to no org, with `ErrTokenNotFound` (404, the answer for someone else's token). Keep the self-revocation of the PAT itself and of tokens of its own org.
3. Keep `GET /api/v1/orgs/:org/tokens` (`GetOrgTokens`) as it is: it is already org-scoped.
4. Note the rule in the comment above `patForbiddenRoutes` (`pat_guard.go:60-74`), and in the PAT section of the authentication docs (`web/docs/`), with the version.

## Tests

- `server/internal/handlers/auth`: a user who belongs to orgs A and B, with a session in each and a PAT bound to A.
  - regression: `GET /auth/tokens` with the PAT returns no token of org B. It fails before the fix.
  - regression: `DELETE /auth/tokens/<B session uid>` with the PAT answers 404, and the B session still refreshes. It fails before the fix.
  - positive control: the same two calls with a session token list both orgs and revoke the B session.
  - positive control: the PAT can still list and revoke tokens of org A, itself included.
