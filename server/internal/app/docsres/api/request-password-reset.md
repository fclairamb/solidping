# Request a password reset email

`POST /api/v1/auth/request-password-reset`

## Authentication

None, public endpoint.

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `email` | string (email) | yes |  |

## Responses

### 200

Reset request accepted (always returned, anti-enumeration)

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `message` | string | no |  |

### 403

Local password login is switched off (`auth.local_login.enabled`), code `LOCAL_LOGIN_DISABLED`.

### 429

Too many requests

Body: an `Error` object (`title`, `code`, `detail`).
