---
model: opus
effort: high
pr: access-controls
automerge: false
---

# Let an organization require two-factor authentication for all its members

Issue: fclairamb/solidping#1433 (part A).

## Problem

ISO 27001 auditors ask "Is MFA enforced?" (Annex A 8.5). Today 2FA (TOTP or a passkey) is a per-user choice
(`web/docs/docs/configuration/authentication.md`, `server/internal/db/models/auth.go:75-77` for TOTP,
`UserPasskey` at `auth.go:518`). An org owner or admin cannot require it, so the honest answer is "no".

## Proposal

### Data and settings
1. Add an ORG-scoped parameter `auth.require_two_factor` (bool, default false) next to the other org keys in
   `server/internal/db/models/parameter.go` (pattern: `ParamKeyTracerouteEnabled`, line 64). No migration: parameters
   are rows in the existing table.
2. Expose it in the org settings API (`server/internal/app/server.go:1038-1039`, `authHandler.GetOrgSettings` /
   `UpdateOrgSettings`) as `requireTwoFactor` (bool). Only owner/admin may change it (reuse the check the handler
   already applies to the other org settings).
3. Server-wide switch for self-hosters: config key `auth.require_two_factor` / env `SP_AUTH_REQUIRE_TWO_FACTOR`
   in `server/internal/config/config.go`. When on, every org behaves as if its parameter were true, the org setting
   cannot turn it off (PATCH with `false` answers `409 CONFLICT`, code `TWO_FACTOR_ENFORCED_BY_SERVER`), and
   `GET` settings returns `requireTwoFactorEnforcedByServer: true` so dash0 shows the toggle locked.
4. One predicate, `auth.HasSecondFactor(ctx, user) bool`: `user.TOTPEnabled` or at least one non-deleted
   `UserPasskey`. Put it next to `auth.PasswordRotationRequired` so every caller agrees on what "has 2FA" means.
5. One predicate, `auth.OrgRequiresTwoFactor(ctx, orgUID) bool`: server switch OR org parameter. Cache it per
   request; it is read on every authenticated call.

### Enabling safely
6. Turning it on fails with `409 CONFLICT`, code `TWO_FACTOR_REQUIRED_FOR_ACTOR`, when the actor has no second
   factor themselves: the admin who flips the switch must not lock themselves out.
7. Turning it on or off records an audit event through `audit.Record` (as `server/internal/oauth/service.go:595`
   does): new event types `org.two_factor_requirement.enabled` / `.disabled` in
   `server/internal/db/models/event.go`, payload `{actorUid, membersWithoutTwoFactor}`. They show up in
   `organization.audit.tsx` with no extra UI work beyond a label.
8. When it is turned on, email every member who has no second factor yet ("<org> now requires two-factor
   authentication, set it up at <link to /d/account/security>"). Reuse the existing mail service and template
   mechanism; send through the job queue, not inline in the PATCH.

### Enforcement (the gate)
9. Add the gate in `server/internal/middleware/auth.go` `RequireAuth`, right after the password-rotation gate
   (line 159-170), same shape: if the request targets an org for which `OrgRequiresTwoFactor` is true, the user
   has no second factor, and the route is not exempt, answer `403` with a new code
   `ErrorCodeTwoFactorRequired = "TWO_FACTOR_REQUIRED"` (`server/internal/handlers/base/base.go`, next to
   `ErrorCodePasswordChangeRequired`, line 126) and a human message constant `auth.TwoFactorRequiredMessage`.
10. Apply the same gate at the two other places the rotation gate lives, written through the same predicates so they
    can never disagree: the MCP resource server (`middleware/auth.go:396-401`) and the realtime websocket handshake
    (`server/internal/handlers/realtimews/handshake.go:130`).
11. Exempt routes (`auth.IsTwoFactorEnrollmentExempt(method, path)`, modelled on `IsPasswordRotationExempt`):
    `GET /auth/me`, `POST /auth/logout`, the TOTP enrolment endpoints, the passkey registration endpoints,
    `POST /auth/change-password` (a user flagged for both must be able to do both), and the user-level routes
    that are not org-scoped (listing and switching orgs, leaving an org) so a member of several orgs can keep
    using the others.
12. The gate is org-scoped, unlike the rotation gate: a user without 2FA keeps full access to orgs that do not
    require it. Which org a request targets is the `:org` path param when present, else the org the credential is
    bound to (see To verify).
13. PATs and OAuth access tokens issued to a member without 2FA are refused on that org by the same gate (they run
    through `RequireAuth`). Agent, heartbeat and status-page tokens are not user credentials and are unaffected.
14. Login: when the org signed into requires 2FA and the user has none, the login still succeeds (password or SSO)
    and the user summary carries `twoFactorEnrollmentRequired: true`, mirroring `mustChangePassword`. Login through
    an IdP (OIDC, SAML, LDAP) is treated the same: we still ask for our own second factor. A later option may trust
    the IdP's MFA; out of scope here, mention it in the docs.

### dash0
15. `web/dash0/src/routes/orgs/$org/organization.settings.tsx`: a "Require two-factor authentication" switch
    (`data-testid="require-two-factor-switch"`), with the count of members who would be blocked and the 409 errors
    rendered inline. Locked with an explanation when enforced by the server.
16. Wherever dash0 handles `PASSWORD_CHANGE_REQUIRED` and `mustChangePassword` (redirect to `/d/change-password`),
    handle `TWO_FACTOR_REQUIRED` and `twoFactorEnrollmentRequired` the same way: redirect to
    `/d/orgs/$org/account/security?enroll=required`, which shows a banner (`data-testid="two-factor-required-banner"`)
    naming the org and offers TOTP or passkey setup plus sign out. Once enrolled, go back to `returnTo`.

### Docs
17. `web/docs/docs/configuration/authentication.md`: new section "Requiring two-factor authentication" (org setting,
    server switch, what members see, PAT behaviour, IdP sign-ins still need 2FA). `server/internal/app/openapi/openapi.yaml`:
    the new settings fields, the new error code, `twoFactorEnrollmentRequired`. `CHANGELOG.md` entry.

## Tests
- `server/internal/handlers/auth`: `HasSecondFactor` true with TOTP only, passkey only, both; false with none and
  with only a deleted passkey.
- Org settings handler: admin enables with own TOTP (200, audit event recorded, parameter stored); admin without
  2FA gets 409 `TWO_FACTOR_REQUIRED_FOR_ACTOR`; `user` role gets 403; PATCH `false` while the server switch is on
  gets 409 `TWO_FACTOR_ENFORCED_BY_SERVER`; disabling records the `.disabled` event.
- Middleware (`server/internal/middleware/auth_test.go` or a new file): member without 2FA on a requiring org gets
  403 `TWO_FACTOR_REQUIRED` on an org route; the same member reaches `GET /auth/me`, logout and TOTP enrolment;
  the same member reaches an org that does not require 2FA (positive control); a member with 2FA passes; a PAT of a
  member without 2FA is refused; MCP and websocket handshake refuse with the same code.
- Login: response carries `twoFactorEnrollmentRequired: true` only on a requiring org.
- Enabling enqueues one notification per member without 2FA and none for members who have it.
- `web/dash0/e2e/`: admin toggles the setting; a second member without 2FA signs in, lands on the enrolment page,
  cannot open checks, enrols TOTP, lands back on the dashboard.

## To verify
- Whether the access token's claims carry an org (and how `RequireAuth` resolves the org for routes without
  `:org`), to implement step 12. Check `claims` in `server/internal/handlers/auth/jwt*.go`.
- Where `GetOrgSettings` / `UpdateOrgSettings` live in `server/internal/handlers/auth/` and which role check they use.
- The exact TOTP enrolment and passkey registration route paths for the exemption list (`server/internal/app/server.go`).
- Where dash0 handles `PASSWORD_CHANGE_REQUIRED` (API client interceptor vs route guard).
- Whether the realtime handshake and MCP know the target org at the point of the check.

## Open questions
- Grace period after enabling (e.g. 7 days during which members are only nagged)? Recommended: no grace period in
  this spec; block at once, as the email warns. Add it later if someone asks.
- Should owners be able to exempt a specific member (break-glass, service accounts)? Recommended: no. Service
  access should use agent or scoped tokens, not a human account without 2FA.

## Resolved open questions
- Grace period: none in this spec. Block members without a second factor as soon as the setting is enabled, as the
  email warns. (autopilot: recommended answer)
- Per-member exemptions: none. Service access uses agent or scoped tokens, not a human account without 2FA.
  (autopilot: recommended answer)
