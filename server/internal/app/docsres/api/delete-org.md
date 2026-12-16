# Delete an organization

`DELETE /api/v1/orgs/{org}`

Permanently deletes the organization. **Owner only** — an admin is refused with 403 FORBIDDEN. The request body must repeat the organization slug as an explicit confirmation; a mismatch is a 422 VALIDATION_ERROR.

Deletion stops every check, revokes every organization-scoped session (including the caller's own), and makes the slug 404 immediately on every surface: the dashboard API, public status pages, badges and the embed widget. The slug is released and may be claimed by a new organization. There is no restore endpoint.

Every OTHER member is signed out for good. The **caller** is not: the 200 response carries a freshly minted replacement session, because the token they used names an organization that no longer resolves. If they still belong to at least one organization, the session is scoped to the first one (`organization` is set, and a `refreshToken` is issued). If they belong to none, the session is org-less — `organization` is absent, `loginAction` is `noOrg`, and there is no `refreshToken` (refresh grants are organization-scoped), exactly like a login by a user with no organization. Either way the caller stays authenticated and `GET /api/v1/auth/me` keeps answering 200.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `slug` | string | yes | The organization's own slug, retyped as confirmation. Must match the `org` path parameter exactly. |

## Responses

### 200

Organization deleted, plus the replacement session for the caller.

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

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 422

Validation error

Body: an `Error` object (`title`, `code`, `detail`).
