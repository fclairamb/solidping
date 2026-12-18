# Start enabling TOTP two-factor authentication

`POST /api/v1/auth/2fa/setup`

Generates a TOTP secret for the caller (stored, not yet enabled) and returns it with a `setupToken` that `/api/v1/auth/2fa/confirm` requires. Adding a sign-in factor needs a re-authentication: `currentPassword` when the account has a password, otherwise a sign-in within the last 10 minutes. Every attempt spends the per-user change-password budget. Refused for personal access tokens and impersonation tokens.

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

Pending TOTP secret

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uri` | string | yes | otpauth:// URI to render as a QR code. |
| `secret` | string | yes | The TOTP secret, for manual entry. |
| `setupToken` | string | yes | Proof of this setup, required by `/api/v1/auth/2fa/confirm`. Expires after 10 minutes. |

### 401

Not authenticated, or `currentPassword` is missing or wrong (error code `INVALID_CURRENT_PASSWORD`).

Body: an `Error` object (`title`, `code`, `detail`).

### 403

The account has no password and the session's sign-in is more than 10 minutes old (error code `REAUTHENTICATION_REQUIRED`), or the credential may not change sign-in factors.

Body: an `Error` object (`title`, `code`, `detail`).

### 409

Resource conflict

Body: an `Error` object (`title`, `code`, `detail`).

### 429

Too many requests

Body: an `Error` object (`title`, `code`, `detail`).
