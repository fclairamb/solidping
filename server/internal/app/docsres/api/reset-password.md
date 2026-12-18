# Set a new password using a reset token

`POST /api/v1/auth/reset-password`

## Authentication

None, public endpoint.

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `token` | string | yes | Password reset token from the emailed link. |
| `password` | string | yes |  |

## Responses

### 200

Password reset

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `message` | string | no |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Local password login is switched off (`auth.local_login.enabled`), code `LOCAL_LOGIN_DISABLED`.

### 410

Reset link has expired or is invalid

Body: an `Error` object (`title`, `code`, `detail`).
