---
model: opus
effort: xhigh
---

# An organization can require two-factor authentication from every member

## Source

Issue #1433, part A (label `iso27001`). It came out of an ISO 27001 gap analysis: Annex A 8.5
(secure authentication) and 5.17 (authentication information). Every audit asks "Is MFA enforced?",
and today the honest answer is "each user decides". Part B of the issue (the access review report)
is `2026-12-13-08-access-review-report.md`. Trusting the IdP's own MFA is left to
`specs/backlog/2026-12-13-09-trust-idp-mfa.md`.

## Problem

Two-factor authentication is a per-user choice (`web/docs/docs/configuration/authentication.md`):

- A user turns on TOTP (`users.totp_enabled`, `POST /auth/2fa/setup` then `/auth/2fa/confirm`) and
  can register passkeys (`user_passkeys`, `passkey_service.go`).
- Every first-factor sign-in of a TOTP user ends in a challenge: password and LDAP in
  `Service.Login` (`service.go`, `if user.TOTPEnabled`), every federated provider (Google, GitHub,
  GitLab, Microsoft, Slack, Discord, OIDC, SAML) in `CompleteOrgLogin` / `twoFAChallenge`
  (`join_policy.go`). A passkey sign-in skips TOTP because a passkey already is two factors
  (`FinishLogin`).
- A user with a passkey and no TOTP who signs in with a password or a provider gets **no** second
  factor: the passkey is an alternative sign-in, not a challenge.
- An org admin cannot require any of this, and cannot see who has it. Nothing stops a member from
  turning TOTP off (`DELETE /auth/2fa`) the day after a review.
- The session does not record whether a second factor was used. The refresh row's `method`
  property does (`password+totp`, `oidc+recovery_code`, `passkey`: `withSecondFactor` in
  `audit.go`), but no claim carries it, so a request cannot be judged on it.

## Proposal

### 1. The setting

- New org setting, owner or admin: **Require two-factor authentication**. Stored as the org
  parameter `auth.require_2fa` (same mechanism as `auth.session_max_duration`:
  `GetOrgParameter`, written by `UpdateOrgSettings`, never reachable from the `usr.` namespace of
  `orgparams`).
- `OrgSettingsResponse` / `UpdateOrgSettingsRequest` gain:
  - `require2fa` (bool, always present);
  - `require2faGraceDays` (write-only, on the request that turns it on: 0, 7, 14 or 30; default 7);
  - `require2faEnforcedFrom` (read-only timestamp: when the grace period ends; equals the switch-on
    time when the grace is 0);
  - `require2faSource` (read-only: `org` or `system`, see section 6).
- Turning it on is refused unless the caller is enrolled (TOTP or a passkey) **and** their current
  session is a two-factor session (section 2): 409 `TWO_FACTOR_ENROLLMENT_REQUIRED` with a message
  telling them to set up their own second factor first. This is the self-lockout guard.
- The demo org (`users.demo` principal's org) refuses the setting: 403 `DEMO_READ_ONLY` already
  covers the PATCH; add a test.
- Turning it off has no precondition. Changing the grace of an org that is already enforcing is not
  offered: turn it off and on again (both audited).

### 2. What counts as a second factor, and a two-factor session

- A user is **enrolled** when `totp_enabled` is true or they have at least one passkey. Recovery
  codes alone are not enrolment (they exist only alongside TOTP anyway).
- A session is a **two-factor session** when the sign-in that opened it was a passkey, or ended with
  an accepted TOTP or recovery code. Record it:
  - on the refresh row, a boolean property `mfa`, set in `startSession` from the method
    (`passkey`, or a method with a `+totp` / `+recovery_code` suffix);
  - in the access token, a new claim `Mfa bool json:"mfa,omitempty"` minted from that property;
  - `Refresh` and `SwitchOrg` copy it, exactly like `signed_in_at` / `AuthTime`
    (`factor_reauth.go`). A refresh never upgrades a session, and an org switch keeps the
    strength of the sign-in it came from.
- Sessions opened before this change carry no `mfa` property: they count as single-factor. In an
  enforcing org they get the re-sign-in answer of section 3. That is intended: the requirement is
  about what the session proved.

### 3. Enforcement

One predicate, `TwoFactorGate(ctx, claims, user, org) (code, message)`, next to
`PasswordRotationRequired` in `internal/handlers/auth`, consulted at the same three choke points:
`RequireAuth` (`internal/middleware/auth.go`, right after the rotation gate), `RequireMCPAuth`
(same file) and the realtime handshake (`realtimews/handshake.go`). It applies only to org-scoped
claims (`claims.OrgSlug != ""`), once the org's effective requirement (section 6) is on and its
grace has ended. It answers one of:

| Situation | Answer |
|---|---|
| Not enforcing yet, or the org does not require it | pass |
| User not enrolled, grace ended | 403 `TWO_FACTOR_ENROLLMENT_REQUIRED` outside the enrolment allowlist |
| User enrolled, session single-factor (dashboard session) | 403 `TWO_FACTOR_SESSION_REQUIRED`: sign in again |
| PAT or MCP/CLI OAuth grant of an enrolled user | pass (section 5) |
| PAT or MCP/CLI OAuth grant of a user not enrolled, grace ended | 403 `TWO_FACTOR_ENROLLMENT_REQUIRED` |
| Impersonation token | pass (the super admin acts; see To verify) |

The enrolment allowlist, written out like `rotationExemptRoutes` (exact method and path, OPTIONS
always exempt):

- `GET /api/v1/auth/me`, `POST /api/v1/auth/logout`;
- `POST /api/v1/auth/2fa/setup`, `POST /api/v1/auth/2fa/confirm`;
- `POST /api/v1/auth/passkeys/register/begin`, `POST /api/v1/auth/passkeys/register/finish`,
  `GET /api/v1/auth/passkeys`;
- `POST /api/v1/auth/switch-org`, so a member of several orgs can go to one that does not enforce.

`TWO_FACTOR_SESSION_REQUIRED` has no allowlist beyond `/auth/me` and `/auth/logout`: the way out is
signing in again.

New error codes in `internal/handlers/base/base.go`: `TWO_FACTOR_ENROLLMENT_REQUIRED`,
`TWO_FACTOR_SESSION_REQUIRED`, `TWO_FACTOR_REQUIRED_BY_ORG` (section 7). Messages name the action
and the endpoint, like `PasswordRotationMessage`, so a CLI or curl user knows what to do.

**Cost.** The gate needs the org's effective setting on every org-scoped request. Keep it in a
small in-process cache keyed by org UID (TTL 30 s), evicted by `UpdateOrgSettings` and broadcast to
the other replicas through the existing `eventNotifier`, as the PAT cache does. Enrolment is read
from the `user` row `RequireAuth` already loads plus a passkey count; add `HasPasskey(userUID)` to
the db service, or a cached count, and measure it: no extra query for orgs that do not enforce.

**Org switch and login.** The login paths already know the target org:

- `SwitchOrg` from a single-factor session into an enforcing org, for an enrolled user: refused with
  `TWO_FACTOR_SESSION_REQUIRED` instead of minting a session that would be refused on every call.
- Password, LDAP and federated logins whose target org enforces, for a user with passkeys and no
  TOTP: today they mint a single-factor session. Instead, answer the 2FA challenge with a new
  `methods: ["passkey"]` field (TOTP users get `["totp"]`, users with both `["totp","passkey"]`),
  and accept a passkey assertion as the second step: `POST /auth/2fa/passkey/begin|finish`,
  bound to the 2FA temp token (same purpose-signed token as `/auth/2fa/verify`). On success the
  method recorded is `<first factor>+passkey` and the session is two-factor. The challenge only
  happens when the target org enforces: a passkey user signing in elsewhere is unchanged.
- A user not enrolled who signs in to an enforcing org after the grace gets a normal session, which
  the gate limits to enrolment. `LoginResponse.user` and `/auth/me` carry the state (section 8) so
  dash0 routes to the enrolment screen at once instead of tripping a 403.

**After enrolment.** `Confirm2FA` and passkey `RegisterFinish` called from a limited session mark
that session's refresh row `mfa: true` and return fresh tokens: the user just proved a first factor
and now a second one (both routes already require a recent sign-in, `reauthenticateForFactor`). The
dashboard continues without a second sign-in.

### 4. Federated sign-in (OIDC, SAML, LDAP, social providers)

- Same rule for everyone: our own TOTP or passkey is required after the IdP, because the IdP's MFA
  is not visible to us today. LDAP users (no local password, `findOrCreateLDAPUser`) and SAML/OIDC
  users enrol a TOTP or passkey exactly like password users; the setup routes do not need a
  password (`reauthenticateForFactor` accepts a recent sign-in).
- The settings screen says so next to the toggle: "Members who sign in with single sign-on are asked
  for SolidPing's own second factor too." Trusting the IdP is the backlog spec
  `2026-12-13-09-trust-idp-mfa.md`.
- The auth.login_succeeded audit row already records the composite method, so an auditor can see
  `oidc+totp` versus `oidc`.

### 5. API tokens and other credentials

- **PATs and MCP/CLI OAuth grants** have no sign-in of their own. Rule: they work in an enforcing
  org only while their owner is enrolled. A non-enrolled owner's PATs and grants get
  `TWO_FACTOR_ENROLLMENT_REQUIRED` after the grace, and work again as soon as the owner enrols.
  Revocation stays the admin's call, from the access review (spec `2026-12-13-08`).
- **Creating** a PAT, approving a device grant (`/auth/device/consent`) or an OAuth consent requires
  a two-factor dashboard session in an enforcing org: it falls out of the gate (a limited or
  single-factor session cannot reach those routes). Record `mfa` on the PAT row's properties at
  creation, so the access review can show which tokens were minted from a two-factor session.
- **Not affected**: agent enrollment keys and private-location agents, status page kiosk tokens,
  heartbeat and badge URLs, the billing service. They are not user credentials.

### 6. Server-wide requirement (self-hosted)

- System parameter `auth.require_2fa` (env `SP_AUTH_REQUIRE_2FA`, koanf `auth.require_2fa`), and
  `auth.require_2fa_grace_until` (RFC 3339, optional). Super admin only, in the system parameters
  screen.
- Effective requirement for an org = system **or** org. The system value is a floor: an org cannot
  turn it off. `require2faSource` is `system` and the toggle is shown on and locked, with "Required
  by the server administrator".
- The grace of a system requirement is `auth.require_2fa_grace_until` when set, otherwise none.
- Super admins are covered by the requirement like everyone else when they act in an org.

### 7. Keeping the requirement true

- `DELETE /auth/2fa` and `DELETE /auth/passkeys/:uid` refuse to remove the user's **last** factor
  while they belong to an enforcing org: 409 `TWO_FACTOR_REQUIRED_BY_ORG`, the detail naming the
  orgs (slugs the user is a member of: no disclosure). Removing TOTP while a passkey remains, or one
  of several passkeys, is fine.
- New members: no grace. An invitee or an auto-joined user of an enforcing org enrols at first sign-in.
- A member who loses their factor:
  1. recovery codes (existing, `POST /auth/2fa/recovery`);
  2. another enrolled factor (a passkey on another device);
  3. otherwise a **super admin** resets it: new `POST /api/v1/system/users/:uid/reset-2fa` in the
     system user directory (`handlers/system/users.go`). It clears TOTP and recovery codes, and
     optionally the passkeys (`{ "passkeys": true }`), revokes every session and OAuth grant of the
     user (not their PATs, which keep the enrolment rule), emails the user, and writes
     `auth.2fa_reset` in every org of the user. The user then signs in and enrols again.
- An **org admin cannot reset another member's factor**. The account is global: an admin of org A
  resetting it would weaken the account in org B. The org admin's tools are removing the member and
  re-inviting them. Document it; in SaaS the reset goes through support, which uses the super-admin
  action after verifying the identity (runbook entry in `wiki/runbooks/`).

### 8. What clients see

- `MeResponse` gains `twoFactor` for the current org:
  `{ "required": true, "source": "org", "enforcedFrom": "...", "enrolled": false, "sessionMfa": false }`,
  omitted when the org does not require it. The same object rides on every login-shaped response
  (through `newUserInfo`'s sibling, not `UserInfo`, which also describes other people).
- dash0:
  - Organization settings: the toggle, the grace picker, the count of members not enrolled yet with
    a link to the Members page filtered on them, the SSO note.
  - During the grace: a banner on every page for a member not enrolled, with the deadline and a
    button to `account/security`.
  - After the grace: a dedicated route `/d/two-factor-required` (like `/d/change-password`) showing
    TOTP setup and passkey registration, plus "switch organization" and "sign out". The 403 codes
    route there.
  - `TWO_FACTOR_SESSION_REQUIRED`: "Your organization requires two-factor sign-in. Sign in again."
    with a sign-out-and-return button (`?returnTo=`).
  - Account security page: the remove buttons explain the `TWO_FACTOR_REQUIRED_BY_ORG` refusal.
  - Members page: a 2FA column (enrolled / not enrolled / not required) and a filter. The full
    picture is the access review.
- Every string in en, fr, de, es, zh.

### 9. Notifications

- When an org turns it on: an email to every member, in their locale (`internal/i18n/recipient`).
  Members not enrolled get the deadline and a link to `account/security`; enrolled members get a
  short notice. Same for a system requirement switched on (to every user with a membership).
- A reminder job (daily, in `jobs/jobtypes`) emails members still not enrolled 2 days before the
  deadline, once. Nothing after the deadline: the next sign-in shows the enrolment screen.
- Email previews in `handlers/emailpreview` for both mails.

### 10. Audit log

New event types in `internal/db/models/event.go`, emitted from the service layer, payloads through
`audit.Redact`:

- `org.2fa_requirement_changed`: `enabled`, `grace_days`, `enforced_from`, actor. Written alongside
  the existing `org.settings_updated` (which keeps listing `require_2fa` in `changed_fields`),
  because this is the event an auditor filters on.
- `auth.second_factor_added` / `auth.second_factor_removed`: `kind` (`totp` or `passkey`), passkey
  name when there is one; recorded in every org of the user, like `auth.email_changed`.
- `auth.recovery_code_used`: recorded in the org of the session (the login row already says
  `+recovery_code`; this one also fires for the remaining-codes count, so an admin sees a member
  burning codes).
- `auth.2fa_reset`: the super-admin reset, actor = the super admin, in every org of the user.
- Refusals by the gate are **not** audited per request (volume). They are logged at debug, and
  counted in a Prometheus counter `solidping_auth_2fa_gate_denied_total{code}`.

The audit page (`organization.audit.tsx`) gets labels for the new types in the five locales.

## Tests

`server/internal/handlers/auth` and `internal/middleware`, table-driven, `t.Parallel()`:

- `TwoFactorGate` matrix: not required, required in grace, required after grace × enrolled or not ×
  two-factor or single-factor session × dashboard session, PAT, MCP grant, impersonation. Each
  denial has a positive control (the same request passing with the other state).
- Enrolment allowlist: every listed route passes from a limited session, and a neighbour route
  (`GET /api/v1/auth/me/export`, `POST /orgs/:org/tokens`) is refused. A test asserts that every
  allowlisted path names a real route, like the PAT forbidden-routes test.
- `mfa` claim: set by passkey, `+totp`, `+recovery_code`, `+passkey` logins; absent after password,
  OIDC or LDAP alone; kept by refresh and switch-org; never upgraded by refresh.
- Login: a passkey-only user signing in with a password to an enforcing org gets
  `requires2Fa` with `methods: ["passkey"]`; to a non-enforcing org gets a session (unchanged).
  Same for an OIDC and a SAML login (fake IdPs already exist in the tests).
- Switch-org from a single-factor session into an enforcing org is refused; from a two-factor one it
  succeeds and the new token keeps `mfa`.
- Enabling: refused for a caller not enrolled or in a single-factor session; refused on the demo org;
  writes `org.2fa_requirement_changed` and `org.settings_updated`.
- System requirement: org cannot turn it off; source `system`; grace from
  `auth.require_2fa_grace_until`.
- Removing the last factor is refused with the org list; removing one of two is allowed.
- Super-admin reset: clears TOTP (and passkeys when asked), revokes sessions and grants, keeps PATs,
  emails, audits in every org; refused to an org admin and to an impersonation token.
- PAT of a non-enrolled member refused after grace, accepted again after enrolment; PAT row carries
  `mfa` when minted from a two-factor session.
- MCP and realtime handshake refuse with the same codes (one test each).
- Postgres and SQLite: the parameter and the PAT property round-trip (existing parameter suites).
- dash0 Playwright (`web/dash0/e2e/`): enable with 0 grace, a second member signs in, lands on
  `/d/two-factor-required`, enrols TOTP, reaches the dashboard without signing in again.

## Docs

- `web/docs/docs/configuration/authentication.md`: a "Requiring two-factor authentication" section
  (org setting, server-wide variable, what counts, SSO note, tokens, recovery, super-admin reset).
- `wiki/features/` page for the gate and the `mfa` claim; `wiki/api-specification/` and
  `server/internal/app/openapi/openapi.yaml` for the new fields, routes and codes (the SDKs are
  generated from it).
- CHANGELOG entry.

## To verify

- Impersonation: the target's org may require 2FA while the super admin's own session is
  single-factor. Recommended: let impersonation through (it is already audited and short-lived) and
  require the super admin's session to be two-factor to start an impersonation into an enforcing
  org. Confirm with the maintainer before implementing the second half.
- Whether the device-authorization (CLI) poll should also refuse to mint for a non-enrolled user in
  an enforcing org, rather than minting a grant the gate then refuses. Recommended: refuse at mint.
- The passkey count query on the hot path: measure on Postgres with 10k users before choosing
  between a column (`users.passkey_count`) and a cache.

## Closing the issue

This spec and `2026-12-13-08-access-review-report.md` together close #1433. The PR implementing the
second of the two **must** carry one `Closes #1433` line; the first one says `Part of #1433`. When
both are archived to `specs/done/`, verify the issue is closed and, if not, close it by hand:

    gh issue close 1433 --comment "Implemented by <PRs>; specs: <archived spec paths>"
