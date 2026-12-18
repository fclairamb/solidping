# Start linking a Discord account to the caller

`POST /api/v1/orgs/{org}/users/me/discord/link-start`

Mints a single-use link token (TTL 15 minutes) and returns the Discord
authorization URL carrying it. Discord sends the browser back to
`/api/v1/auth/discord/callback`, which binds the Discord account that
completed the round trip to the caller and emails the account owner a
"Discord account linked" notice.

A linked Discord identity signs in, so this is a new sign-in factor and
needs a re-authentication: `currentPassword` when the account has a
password, otherwise a sign-in within the last 10 minutes. Every attempt
spends the per-user change-password budget. Refused for personal
access tokens and impersonation tokens. Returns `VALIDATION_ERROR` when
the instance has no Discord bot configured.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Request body

Optional.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `redirectUri` | string | no | Same-origin dashboard path to return to after the round trip. Anything else lands on the dashboard root. Example: `"/d/orgs/acme/account/notifications"`. |
| `currentPassword` | string | no | The password currently on the account. Required unless the account has no password (it then needs a sign-in within the last 10 minutes). |

## Responses

### 201

Link round trip started

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `url` | string | yes | The Discord authorization URL, carrying the single-use link token. |
| `expiresAt` | string (date-time) | yes | When the token stops working (15 minutes after minting). |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Not authenticated, or `currentPassword` is missing or wrong (error code `INVALID_CURRENT_PASSWORD`).

Body: an `Error` object (`title`, `code`, `detail`).

### 403

The account has no password and the session's sign-in is more than 10 minutes old (error code `REAUTHENTICATION_REQUIRED`), or the request runs under impersonation or a personal access token.

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 429

Too many requests

Body: an `Error` object (`title`, `code`, `detail`).
