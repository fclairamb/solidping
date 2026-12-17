# Confirm and enable TOTP two-factor authentication

`POST /api/v1/auth/2fa/confirm`

Checks a code from the authenticator against the pending secret and enables two-factor authentication. Returns the recovery codes, once. `setupToken` must be the one `/api/v1/auth/2fa/setup` returned with that secret (it expires after 10 minutes). A notice email is sent to the account's address.

## Authentication

`Authorization: Bearer <token>`.

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `code` | string | yes | A current code from the authenticator. |
| `setupToken` | string | yes | The `setupToken` returned by `/api/v1/auth/2fa/setup`. |

## Responses

### 200

Two-factor authentication enabled

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `recoveryCodes` | array of string | yes |  |

### 400

Missing code, no pending setup, or a missing, expired or mismatched `setupToken` (error code `INVALID_SETUP_TOKEN`).

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Not authenticated, or the code is wrong (error code `INVALID_2FA_CODE`).

Body: an `Error` object (`title`, `code`, `detail`).

### 409

Resource conflict

Body: an `Error` object (`title`, `code`, `detail`).
