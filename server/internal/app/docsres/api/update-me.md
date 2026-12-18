# Update the authenticated user's profile

`PATCH /api/v1/auth/me`

Updates the display name and, optionally, the sign-in email.

Changing `email` requires `currentPassword`. The address is trimmed
and lowercased, the account's email verification is cleared, every
other session of the user is signed out (the caller's own session is
kept), and a notice is sent to the previous address when email
sending is configured. Sending the current address (in any case) is
a no-op. Refusals: `400 VALIDATION_ERROR` for a malformed address,
`403 INVALID_CURRENT_PASSWORD` for a missing or wrong password,
`403 FORBIDDEN` for an account without a password (change the email at
the identity provider), `403 DEMO_READ_ONLY` for the shared demo
account, `403 IMPERSONATION_FORBIDDEN` for an impersonation token, and
`409 CONFLICT` when another account already uses the address. Records
`auth.email_changed` in each of the user's organizations.

`preferences` sets the language and timezone the server writes this
user's emails in, and the dashboard's availability window. Every field
is optional (a preferences-only body is valid); an empty string clears
one. `400 VALIDATION_ERROR` for a locale outside en, fr, de, es, zh, pt-BR,
pt-PT (a full tag such as `fr-FR` is accepted and stored as `fr`), a timezone the
IANA database does not know, or a dashboard window other than 24h, 7d,
30d.
Nothing is written when any field is refused.

## Authentication

`Authorization: Bearer <token>`.

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `name` | string | no | New display name for the authenticated user. |
| `email` | string (email) | no | New sign-in email. Requires currentPassword when it differs from the current one. |
| `currentPassword` | string | no | The account's current password, required to change the email. |
| `preferences` | UpdatePreferencesRequest | no | Partial update. An absent field is left alone; an empty string clears it. |
| `preferences.locale` | string | no | en, fr, de, es, zh, pt-BR or pt-PT. A full BCP 47 tag (fr-FR) is stored as its language; Portuguese has two variants and a bare pt (or pt-AO) resolves to pt-PT. Example: `"fr"`. |
| `preferences.timezone` | string | no | IANA zone name. Example: `"Europe/Paris"`. |
| `preferences.dashboardWindow` | string | no | 24h, 7d or 30d. Any other value is refused with 400 VALIDATION_ERROR. Example: `"7d"`. |
| `preferences.glanceRows` | integer | no | 10, 25, 50 or 100; 0 resets to the default. Any other value is refused with 400 VALIDATION_ERROR. Example: `25`. |

## Responses

### 200

Updated user information

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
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
| `organizations` | array of OrganizationMemberSummary | no |  |
| `organizations[].slug` | string | no |  |
| `organizations[].name` | string | no |  |
| `organizations[].role` | string | no | One of: `owner`, `admin`, `user`, `viewer`. |
| `impersonation` | object | no | Present only when the caller's token is a super-admin impersonation token (see POST /api/v1/system/users/{uid}/impersonate). |
| `impersonation.impersonatorUid` | string (uuid) | no |  |
| `impersonation.impersonatorEmail` | string | no |  |
| `impersonation.expiresAt` | string (date-time) | no |  |
| `credentialsEncryptionDisabled` | boolean | no | True only for a super admin when no master key is configured: stored secrets are in plaintext until SP_ENCRYPTION_MASTER_KEY (or SP_ENCRYPTION_MASTER_KEY_FILE) is set. Absent otherwise. |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 409

Resource conflict

Body: an `Error` object (`title`, `code`, `detail`).
