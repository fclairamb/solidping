# Self-service account registration

`POST /api/v1/auth/register`

Stores a pending registration and emails a confirmation link. When
`auth.registration_max_pending_per_ip` is set (default 10 in SaaS
mode, off otherwise), the caller's IP may sign up at most once a
minute (`429` with `Retry-After`) and have at most that many sign-ups
waiting for confirmation from the last 24 hours (`429`). A refused
request sends nothing. Confirming a registration frees its slot.

## Authentication

None, public endpoint.

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `name` | string | no |  |
| `email` | string (email) | yes |  |
| `password` | string | yes |  |
| `locale` | string | no | The browser's language, the account's starting email language. Optional and lenient: a full tag is reduced to its language, an unsupported one is ignored. Example: `"fr"`. |
| `timezone` | string | no | The browser's IANA zone. Optional; an unknown zone is ignored. Example: `"Europe/Paris"`. |

## Responses

### 200

Registration accepted; confirmation email sent

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `message` | string | no |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Local password login is switched off (`auth.local_login.enabled`), code `LOCAL_LOGIN_DISABLED`.

### 429

Too many requests

Body: an `Error` object (`title`, `code`, `detail`).
