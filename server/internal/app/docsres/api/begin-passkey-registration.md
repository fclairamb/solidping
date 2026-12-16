# Start registering a passkey

`POST /api/v1/auth/passkeys/register/begin`

Returns the WebAuthn creation options and a sealed `session` to send back to `/api/v1/auth/passkeys/register/finish`. Adding a sign-in factor needs a re-authentication: `currentPassword` when the account has a password, otherwise a sign-in within the last 10 minutes.

## Authentication

`Authorization: Bearer <token>`.

## Request body

Optional.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `currentPassword` | string | no | The password currently on the account. Required unless the account has no password (it then needs a sign-in within the last 10 minutes). |

## Responses

### 200

WebAuthn creation options

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `options` | object | no | PublicKeyCredentialCreationOptions, as navigator.credentials.create expects. |
| `session` | string | no |  |

### 401

Not authenticated, or `currentPassword` is missing or wrong (error code `INVALID_CURRENT_PASSWORD`).

Body: an `Error` object (`title`, `code`, `detail`).

### 403

The account has no password and the session's sign-in is more than 10 minutes old (error code `REAUTHENTICATION_REQUIRED`), or the credential may not change sign-in factors.

Body: an `Error` object (`title`, `code`, `detail`).

### 429

Too many requests

Body: an `Error` object (`title`, `code`, `detail`).

### 503

WebAuthn is not configured on this server.

Body: an `Error` object (`title`, `code`, `detail`).
