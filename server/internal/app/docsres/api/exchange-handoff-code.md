# Redeem a federated-login handoff code

`POST /api/v1/auth/handoff/exchange`

A federated login (Google, GitHub, GitLab, Microsoft, Discord, Slack,
OIDC, SAML) ends with a redirect to `/d/auth/complete?code=...`. The
code is single use and expires after 60 seconds; this endpoint trades
it for the session the provider callback minted, in the login
response shape. An unknown, reused, expired or forged code always
gets the same 401 body.

A user with TOTP enabled gets no session from the callback: the
exchange then answers `requires2Fa` and `tempToken` (plus `returnTo`
and `membershipPending`), with no token and no user, and sets no
cookie. The sign-in finishes through `/api/v1/auth/2fa/verify`.

## Authentication

None, public endpoint.

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `code` | string | yes | The single-use code from the /d/auth/complete redirect. |

## Responses

### 200

Session handed over

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `accessToken` | string | no |  |
| `refreshToken` | string | no |  |
| `expiresIn` | integer | no |  |
| `user` | UserSummary | no |  |
| `user.uid` | string (uuid) | no |  |
| `user.email` | string (email) | no |  |
| `user.name` | string | no |  |
| `user.avatarUrl` | string | no |  |
| `user.role` | string | no | One of: `owner`, `admin`, `user`, `viewer`. |
| `user.mustChangePassword` | boolean | no | True when this account must rotate its password before it can do anything else. The session returned alongside this flag reaches only POST /auth/change-password, GET /auth/me and POST /auth/logout; every other endpoint answers 403 with code PASSWORD_CHANGE_REQUIRED. Omitted when false. |
| `user.mustChangeEmail` | boolean | no | True while mustChangePassword is true and the account still signs in with the published default admin address. The forced password screen then also offers to set a real email through the `email` field of POST /auth/change-password. Omitted when false. |
| `user.twoFactorEnrollmentRequired` | boolean | no | True when the organization of this session requires two-factor authentication and the account has no second factor yet. The session reaches only GET /auth/me, POST /auth/logout, the TOTP setup and passkey registration endpoints, POST /auth/change-password and POST /auth/switch-org; the organization's other endpoints answer 403 with code TWO_FACTOR_REQUIRED. Omitted when false. |
| `user.preferences` | UserPreferences | no | What the user picked: the language and timezone of their emails, and dashboard settings that follow them across browsers. Present on /auth/me and every login response, `{}` when nothing is set (emails then use English and UTC, the dashboard its defaults). |
| `user.preferences.locale` | string | no | Language of the user's emails. Omitted when not set. One of: `en`, `fr`, `de`, `es`, `zh`, `pt-BR`, `pt-PT`. |
| `user.preferences.timezone` | string | no | IANA zone name (e.g. Europe/Paris) dates are shown in. Omitted when not set. Example: `"Europe/Paris"`. |
| `user.preferences.dashboardWindow` | string | no | Trailing window of the dashboard's availability figures. Omitted when not set, which means 24h. One of: `24h`, `7d`, `30d`. Example: `"7d"`. |
| `user.preferences.glanceRows` | integer | no | Number of checks the dashboard's "Checks at a glance" card shows. Omitted when not set, which means 10. One of: `10`, `25`, `50`, `100`. Example: `25`. |
| `organization` | OrganizationSummary | no |  |
| `organization.uid` | string (uuid) | no |  |
| `organization.slug` | string | no |  |
| `organization.name` | string | no |  |
| `organizations` | array of OrganizationMemberSummary | no | Available organizations for the user. |
| `organizations[].slug` | string | no |  |
| `organizations[].name` | string | no |  |
| `organizations[].role` | string | no | One of: `owner`, `admin`, `user`, `viewer`. |
| `loginAction` | string | no | Indicates how the frontend should handle the login result. One of: `""`, `orgRedirect`, `orgChoice`, `noOrg`. |
| `requires2Fa` | boolean | no | The user has TOTP enabled: no session was issued. Send the code (or a recovery code) with `tempToken` to `/api/v1/auth/2fa/verify` (or `/api/v1/auth/2fa/recovery`). The response then carries only this flag and `tempToken`. |
| `tempToken` | string | no | Short-lived 2FA token, only with `requires2Fa`. It is not a bearer token. |
| `returnTo` | string | no | Where the login was started from. A hint; the dashboard only follows a same-origin path in the session's org. |
| `membershipPending` | string | no | Slug of the org that has not admitted the user yet (org-less session only) |
| `roleChanges` | array of string | no | Login diagnostics of the OIDC group claim: the roles it granted or revoked during this login (`*_kept_last`: a revoke skipped to keep the last admin). Omitted when nothing changed. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 422

Validation error

Body: an `Error` object (`title`, `code`, `detail`).
