# Create a new organization

`POST /api/v1/orgs`

Creates a new organization, makes the caller its OWNER, and returns a session scoped to the new org. Any authenticated user may create an organization; it is always created for the caller (the owner is taken from the access token, never from the request body). A slug freed by a previously deleted organization may be claimed again.

## Authentication

`Authorization: Bearer <token>`.

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `name` | string | yes | Human-readable organization name. |
| `slug` | string | no | URL-friendly identifier (3-20 chars, lowercase alphanumeric with hyphens). **Optional** — omit it and the server derives one from `slugBase` or `name` (see below), appending a numeric suffix on collision, so a first-time user never has to invent a URL identifier. A slug that IS supplied is taken literally: invalid answers 422, already taken answers 409. |
| `slugBase` | string | no | A preferred candidate to derive the slug from, consulted only when `slug` is omitted — e.g. a first name, when `name` is a localized possessive sentence whose boilerplate prefix would otherwise dominate the 20-char slug cap. Unlike `slug`, this is a HINT: it is normalized and suffixed on collision the same way as `name`, and silently ignored (falling back to `name`) when it normalizes to nothing usable — it never answers 422 or 409. Ignored entirely when `slug` is also supplied. |

## Responses

### 201

Organization created

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | yes |  |
| `slug` | string | yes |  |
| `name` | string | yes |  |
| `logoUrl` | string, nullable | no | The organization's logo: an absolute http(s) URL, or a relative `/pub/assets/{fileUid}` path for an uploaded image. Null when the organization has no logo. |
| `accessToken` | string | yes | Access token scoped to the new organization. |
| `refreshToken` | string | yes |  |
| `expiresIn` | integer | yes | Access token lifetime in seconds. |
| `tokenType` | string | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 409

Resource conflict

Body: an `Error` object (`title`, `code`, `detail`).

### 422

Validation error

Body: an `Error` object (`title`, `code`, `detail`).
