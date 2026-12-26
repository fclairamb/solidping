# Authentication

Login, account lifecycle, personal access tokens, second factors, passkeys, and
the external identity providers (OAuth, OIDC, SAML).

## Public

### POST /api/v1/auth/login
Password login. Returns access token, refresh token, and user info. Body accepts optional `org` field.
- `email` is an email address or a username (issue #1751). The email always wins; a username matches in any case, with surrounding spaces ignored.
- An account matched by email with a local password never reaches LDAP. One matched by username does, after a wrong local password. A passwordless account matched by username is searched in the directory by what was typed, then by its email if no entry was found.
- Every refusal is the same 401 `INVALID_CREDENTIALS`, after two password hashes whoever the identifier names, with one exception:
- 403 `EMAIL_NOT_CONFIRMED` when the address has a sign-up waiting for its email confirmation **and** the password is the one of that sign-up (spec 2026-12-25-02). It is only checked once the local password and LDAP have refused, and it never signs anybody in. The audit log keeps the reason `invalid_credentials`: an org's admins must not learn that an address has a pending sign-up.

### POST /api/v1/auth/refresh
Refresh an expired access token using a refresh token.

### POST /api/v1/auth/register
Register a new user account. Sends a confirmation email.

Body: `{ name?, email, password, attribution? }`. `attribution` is the campaign
context the dashboard captured from the landing URL — `{ utmSource, utmMedium,
utmCampaign, utmTerm, utmContent, clickIdKind, clickId, landingPath, capturedAt }`,
all optional. It is normalized (unknown keys dropped, values capped at 200
characters, `clickIdKind` limited to `gclid`/`gbraid`/`wbraid`/`msclkid`) and
stored on the user at confirmation, never updated afterwards.

`locale` and `timezone` (optional, spec 2026-10-21-01) are the browser's
language and IANA zone. They become the account's starting `preferences` at
confirmation. Lenient: `fr-FR` is stored as `fr`, an unsupported language or an
unknown zone is dropped, never a `400`.

**Anti-enumeration (specs 2026-09-25-30 and 2026-12-25-02):** always answers
`200` with the same `{ message }` body whether or not the email is already
registered, so callers must not key on a distinct "email already taken" error.
An already-registered email leaves a pending entry like any other, with the
submitted password but no confirmation token: nothing can ever confirm it.
Without that entry, signing up at an address and then signing in with the chosen
password would tell whether it has an account (`EMAIL_NOT_CONFIRMED` for a free
address, `INVALID_CREDENTIALS` for a taken one). The owner gets the "You already
have an account" email (`account-exists.html`, in the account's language), with
links to sign in and to reset the password, instead of a confirmation link.

Pending entries are keyed by the lowercased address
(`email_registration:<address>`) and live 3 days.

**Per-IP limits:** both are on when `auth.registration_max_pending_per_ip` is above
0 (default 10 in SaaS mode, 0 otherwise; off in test run mode unless
`SP_AUTH_REGISTRATION_MAX_PENDING_PER_IP` is set). The client IP follows the
trusted-proxy rules of `server.rate_limiting.trusted_proxies`.
- Once a minute: a second request from the same IP within a minute gets
  `429 RATE_LIMITED` with `Retry-After: 60` (counter `registration_ip_rl:<ip>`,
  bumped atomically, so a parallel burst lets one through on any replica).
- Pending: the pending entry keeps the client IP. An IP with that many pending
  entries written in the last 24 hours gets `429 RATE_LIMITED` without
  `Retry-After`. Confirming deletes the entry and frees the slot; re-registering
  an address that is already pending rewrites its entry and is not counted
  against itself.
- Nothing is stored or sent on a refusal. Both checks run before the taken-email
  branch, and a taken email spends the minute and a slot like a real sign-up, so
  neither can tell which addresses have an account.

**Per-address email cap (spec 2026-12-26-01):** sign-ups send at most 5 emails to
an address in 24 hours (counter `registration_mail_day:<sha256(address)>`,
lowercased), whatever the per-IP setting. It is spent after the per-IP limits,
whether or not the address has an account. Over the cap neither the confirmation
nor the "You already have an account" email is sent; the pending entry is still
written and the answer is the same `200`, never a `429`, which would tell that
someone else signed up with the address. The counter is separate from the resend
one, so `resend-confirmation` can still send a link for the last sign-up.

### POST /api/v1/auth/resend-confirmation
Send the email of a pending sign-up again (spec 2026-12-25-02). Body: `{ email }`.
- `422` for a missing email; otherwise always `200` with the same `{ message }`,
  whether the address has a pending sign-up, an account, neither, or is
  malformed. Everything that depends on the address runs after the response.
- A pending sign-up gets a new confirmation link, in the language it was made
  in. The new link expires with the pending sign-up, and the links already sent
  keep working until one is used or a new sign-up is made for the address. A
  sign-up made at an address with an account gets the "You already have an
  account" email again.
- Per address: one email a minute, the sign-up's included, and 5 resends in 24
  hours. Over that the answer is still `200`, and nothing is sent.
- Per client IP (trusted-proxy rules): 5 requests a minute, then
  `429 RATE_LIMITED` with `Retry-After: 60`.

### POST /api/v1/auth/confirm-registration
Confirm a registration via email token. Returns access token.

### POST /api/v1/auth/request-password-reset
Request a password reset email.

### POST /api/v1/auth/reset-password
Reset password using a reset token.

### GET /api/v1/auth/invite/:token
Get invitation details by token (used to pre-fill the accept-invite form).

### POST /api/v1/auth/accept-invite
Accept an organization invitation and return a session. Auth: optional.
- No account for the invited email: anonymous, with a `password` (at least 8 characters); the account is created.
- Existing account: must be signed in as that account. Anonymous gets 401 `INVITE_LOGIN_REQUIRED`; another signed-in account gets 403 `INVITE_EMAIL_MISMATCH` (spec 2026-10-16-06).
- A presented but invalid credential gets 401 (no anonymous fallback). Refused under impersonation (403 `IMPERSONATION_FORBIDDEN`).
- Optional `locale` and `timezone` seed the `preferences` of a newly created account, leniently as on register. An existing account keeps its own.
- While local login is off (`auth.local_login.enabled` false), a new account with a password, or any request carrying a `password`, gets 403 `LOCAL_LOGIN_DISABLED` and nothing is written. An invitee signed in through SSO accepts with no password, which keeps working.

### POST /api/v1/auth/2fa/verify
Verify a 2FA code during login (when login returns a 2FA challenge).

### POST /api/v1/auth/2fa/recovery
Use a recovery code to bypass 2FA during login.

### GET /api/v1/auth/providers
List enabled authentication providers (password, OAuth providers). Auth: public
- `localLogin` (bool) is false while local password login is switched off (`auth.local_login.enabled`, spec 2026-11-21-02): the login page then hides the email/password form, the forgot-password and sign-up links. `registrationEnabled` is false too.

### Local login switch
While `auth.local_login.enabled` (env `SP_LOCAL_LOGIN_ENABLED`) is false, `POST /auth/login` (password and LDAP), `/register`, `/resend-confirmation`, `/confirm-registration`, `/request-password-reset`, `/reset-password` and `/change-password` answer 403 `LOCAL_LOGIN_DISABLED`, and so does `/accept-invite` when it would create or use a password. The routes stay mounted and the value is read per request, so a DB toggle needs no restart. Passkeys, the OAuth/OIDC/SAML providers, API tokens, the device flow and the MCP OAuth server keep working. With no SSO provider configured and enabled, local login stays on (fail open, warning at boot) and `PUT /api/v1/system/parameters/auth.local_login.enabled` with `false` answers 400.

## Authenticated

### POST /api/v1/auth/logout
Logout and invalidate the current session. Auth: required

### POST /api/v1/auth/switch-org
Switch the user's active organization context. Auth: required

### GET /api/v1/auth/me
Get the current authenticated user's profile. Auth: required

`organization` is `null` for an org-less session. That covers two cases, both
`200`: a token minted with no org slug (a user who belongs to nothing), and a
token whose org slug **no longer resolves** — the org was deleted or renamed
while the token was in flight. The second case used to `401`, which logged a
user out on a plain reload right after they deleted their own org; the user's
authentication is intact, only their org context is gone, so the response
degrades instead.

`user.preferences` (spec 2026-10-21-01) is `{ locale?, timezone? }`: the
language (`en`, `fr`, `de`, `es`) and IANA zone the server writes this user's
emails in. Always present, `{}` when nothing is set (emails then use English and
UTC). Every login-shaped response carries the same `user` object.

### PATCH /api/v1/auth/me
Update the current user's profile. Auth: required. Refused for impersonation
tokens (`403 IMPERSONATION_FORBIDDEN`).

Body: `name`, `username`, and optionally `email` + `currentPassword` (spec 2026-09-30-08).
A changed email is trimmed and lowercased, clears `email_verified_at`, revokes
every other session refresh token (the caller's is kept), notifies the old
address when email is enabled, and records `auth.email_changed`. Errors: `400
VALIDATION_ERROR` (malformed), `403 INVALID_CURRENT_PASSWORD`, `403 FORBIDDEN`
(password-less account), `403 DEMO_READ_ONLY`, `409 CONFLICT` (address taken,
case-insensitive), `429 RATE_LIMITED` (shares the change-password counter).

`username` sets the optional sign-in name (issue #1751): `null` or absent leaves
it alone, `""` clears it, the current value is a no-op. Trimmed and lowercased,
then `^[a-z0-9][a-z0-9._-]{1,30}[a-z0-9]$`. No password is asked. Errors: `400
VALIDATION_ERROR` (outside the grammar, or reserved: `admin`, `administrator`,
`root`, `system`, `support`, `security`, `solidping`, open to super admins),
`409 CONFLICT` (another live account has it as username or as email), `429
RATE_LIMITED` (10 attempts per hour and account, successes included, clearing
excluded), `403 PAT_FORBIDDEN`, `403 IMPERSONATION_FORBIDDEN`, `403
DEMO_READ_ONLY`. Records `auth.username_changed` in each org of the user. No
endpoint tells whether a name is free. `user.username` is on every login-shaped
response and `/auth/me`, omitted when unset.

`preferences: { locale?, timezone? }` updates the email language and timezone
field by field: an absent field is kept, `""` clears it, and a body with only
`preferences` is valid. `locale` accepts a BCP 47 tag and stores its language
(`fr-FR` becomes `fr`); anything outside `en`, `fr`, `de`, `es` is `400
VALIDATION_ERROR`, as is a zone `time.LoadLocation` does not know (or `Local`).
Nothing is written when a field is refused. Demo, impersonation and
must-change-password sessions cannot reach this route (`403`), so clients must
not try to sync preferences for them.

### GET /api/v1/me/ui-state/:key
### PUT /api/v1/me/ui-state/:key
### DELETE /api/v1/me/ui-state/:key
Small per-user, per-organization UI preferences (spec 2026-08-28-17). Auth:
required. Deliberately not under `/orgs/:org` — the entry belongs to the
authenticated **user**, and the organization it is about is part of the key.

`GET` answers `{ "value": { … } }`, or `404` when nothing is stored (the
ordinary case, not an error). `PUT` takes a JSON **object** and echoes it back.
`DELETE` answers `204`, and is idempotent — removing an absent entry succeeds.

Two constraints keep this from becoming a general-purpose key-value store, and
both are `VALIDATION_ERROR` (`400`) when violated:

- **Key allowlist.** v1 accepts `onboarding.<org>` only, where `<org>` is an
  organization slug or UID. The reference is resolved server-side and the entry
  is stored under the org's **UID**, so a rename does not orphan a preference
  while callers keep passing the slug they already have. An org that does not
  resolve answers `404 ORGANIZATION_NOT_FOUND`.
- **Size cap.** The body is read through a 4 KiB limit.

Entries are user-scoped rows in `state_entries`; one user can never read,
overwrite or delete another user's entry, even for the same organization.

Today's only consumer is the dashboard's getting-started checklist, which
stores `{ "dismissedAt": "<ISO8601>" }` and offers a re-enable control on
`/orgs/:org/account/profile`.

### GET /api/v1/auth/tokens
List all personal access tokens for the current user across all organizations. Auth: required

### DELETE /api/v1/auth/tokens/current
Revoke the token the request is authenticated with (self-revoke / "sign out
everywhere else" style flows). Auth: required. Registered **before** the
`:tokenUid` param route so chi matches the literal `current` segment first —
keep that ordering if the routes are ever reshuffled.

It also accepts an MCP OAuth access token, which is otherwise refused on every
REST route (spec 2026-10-16-12): dropping your own grant is never an
escalation. The only other REST routes an MCP credential reaches are
`GET /api/v1/auth/me` and `POST /api/v1/orgs/:org/tokens`, for the first-party
`solidping-cli` client with the full `mcp` scope (legacy loopback CLI login,
kept for two releases).

### DELETE /api/v1/auth/tokens/:tokenUid
Revoke a personal access token. Auth: required

### POST /api/v1/auth/2fa/setup
Begin 2FA setup. Returns a TOTP secret and QR code URI. Auth: required

### POST /api/v1/auth/2fa/confirm
Confirm 2FA setup by verifying a TOTP code. Auth: required

### DELETE /api/v1/auth/2fa
Disable 2FA for the current user. Auth: required

## Passkeys (WebAuthn)

Login ceremonies are public (the user is not yet authenticated); registration
and management require a session.

### POST /api/v1/auth/passkeys/login/begin
Start a passkey login ceremony. Returns the WebAuthn assertion options. Auth: public

### POST /api/v1/auth/passkeys/login/finish
Complete the login ceremony with the authenticator's assertion. Returns access
and refresh tokens on success. Auth: public

### POST /api/v1/auth/passkeys/register/begin
Start registering a new passkey for the current user. Auth: required

### POST /api/v1/auth/passkeys/register/finish
Complete passkey registration with the authenticator's attestation. Auth: required

### GET /api/v1/auth/passkeys
List the current user's registered passkeys. Auth: required

### PATCH /api/v1/auth/passkeys/:uid
Rename a passkey. Auth: required

### DELETE /api/v1/auth/passkeys/:uid
Remove a passkey. Auth: required

## OAuth Providers (Conditional)

Each provider is only registered if its `ClientID` is configured. All are public.

Every provider callback (and the Slack app install) ends the same way
(spec 2026-09-25-12): the minted session is stored under a single-use handoff
code and the browser is redirected to
`/d/auth/complete?code=<code>[&membershipPending=<slug>]`. No token is ever in
that URL. The login's `redirect_uri` travels inside the stored session as
`returnTo`. `membershipPending` is set when the org did not admit the user
(the session is then org-less) and a join request was opened.

### POST /api/v1/auth/handoff/exchange
Redeem a handoff code. Body: `{"code": "..."}`. Auth: public (the code is the
credential).

- The code is 32 random bytes (base64url), expires after 60 s and is deleted
  on first use (one `DELETE ... RETURNING`, so concurrent exchanges have one
  winner).
- Storage: `auth_handoff_codes`, keyed by the SHA-256 of the code. The session
  payload is AES-256-GCM sealed under a key derived from the code, so a
  database dump yields neither a code nor a token. Expired rows are swept by
  the state-cleanup job.
- `200`: the login response shape (`accessToken`, `refreshToken`,
  `expiresIn`, `tokenType`, `user`, `organization`, `organizations`,
  `loginAction`), plus `returnTo`, `membershipPending` and `roleChanges`
  (login diagnostics of the OIDC group claim, omitted when empty:
  `super_admin_granted`, `super_admin_revoked`, `super_admin_kept_last`,
  `org_owner_granted`, `org_admin_granted`, `org_admin_revoked`,
  `org_admin_kept_last`; see [features/sso.md](../features/sso.md)). An org-less session
  has no `refreshToken` and no `organization`, and `loginAction` is `noOrg`.
  Also sets the `access_token` cookie, like login.
- `401 UNAUTHORIZED`: unknown, used, expired or forged code. Always the same
  body.
- `422`: the body is not JSON.

### GET /api/v1/auth/app-sign-in?requestId=...
### POST /api/v1/auth/app-sign-in/confirm
### POST /api/v1/auth/app-sign-in/cancel
Confirmation of a sign-in started by a mobile app
([features/sso.md](../features/sso.md#sign-in-started-by-a-mobile-app)): that callback redirects to
`/d/auth/app/confirm?requestId=<id>` instead of issuing a code. Auth: public, the credential is the
`app_sign_in` cookie the callback set in that browser.

- `GET` returns the account being signed in: `{"email": "...", "name": "..."}`.
- The `POST`s take `{"requestId": "..."}` and return `{"redirectUrl": "..."}`, the app's address
  with `code` (confirm) or `error=access_denied` (cancel, which also revokes the session). Either
  one consumes the pending sign-in.
- `401 UNAUTHORIZED`: no cookie, the cookie of another sign-in, or one that expired (5 minutes) or
  was already answered. Always the same body.

### GET /api/v1/auth/slack/login
### GET /api/v1/auth/slack/callback

### POST /api/v1/auth/slack/exchange
**Legacy, remove after the next release** (spec 2026-09-25-12). Redeems a Slack
app-install code minted into `state_entries` (`slack-exchange`) by a pod still
on the previous release. Current installs use `/auth/handoff/exchange`.
Auth: public

### GET /api/v1/auth/google/login
### GET /api/v1/auth/google/callback

### GET /api/v1/auth/github/login
### GET /api/v1/auth/github/callback

### GET /api/v1/auth/microsoft/login
### GET /api/v1/auth/microsoft/callback

### GET /api/v1/auth/gitlab/login
### GET /api/v1/auth/gitlab/callback

### GET /api/v1/auth/discord/login
### GET /api/v1/auth/discord/callback

## OIDC (generic)

Registered when a generic OIDC provider is configured. Both public.

### GET /api/v1/auth/oidc/login
Begin the OIDC authorization-code flow (redirects to the provider).

### GET /api/v1/auth/oidc/callback
OIDC redirect target. Exchanges the code, provisions/links the user, and issues
SolidPing tokens.

Group mapping (spec 2026-11-21-02): the groups are read from the validated ID
token claim `auth.oidc.groups_claim` (default `groups`; an array of strings, a
string or a space-separated string), merged with the userinfo response of the
same exchange when its `sub` matches. Never from the request or the state.
- `auth.oidc.super_admin_groups`: members are super admins, synced on every
  login. A claim grant is recorded as `users.super_admin_source = 'oidc'` and
  revoked by the next login without the group; a local super admin is never
  demoted, the last super admin never revoked. `auth.super_admin_changed` is
  recorded on each grant and revoke.
- `auth.oidc.org_admin_groups`: members get the `admin` role in the login org,
  joining it if needed (grant-only: leaving the group does not demote, an owner
  is never touched). `member.joined` / `member.role_changed` with source
  `oidc_group`.
- While super-admin groups are set, an empty org is not handed to the first
  user who signs in: only a super-admin group member becomes its owner.

## SAML

Registered when a SAML identity provider is configured. All public — the SAML
assertion itself is the credential.

### GET /api/v1/auth/saml/login
Begin the SAML flow (redirect or POST binding to the IdP).

### POST /api/v1/auth/saml/acs
Assertion Consumer Service. Consumes the IdP's SAMLResponse, provisions/links
the user, and issues SolidPing tokens.

### GET /api/v1/auth/saml/metadata
Service-provider metadata XML, for upload into the IdP.
