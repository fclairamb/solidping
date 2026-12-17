# Update the organization profile

`PATCH /api/v1/orgs/{org}`

Updates the organization's name, URL slug and/or logo. **Owner only** — an admin is refused with 403 FORBIDDEN. Standard PATCH semantics: an omitted field is left untouched, and `logoUrl` accepts `null` (or an empty string) to clear the logo.

Renaming the slug moves every URL of the organization, including the public ones — status pages, SVG badges and the embed widget. Existing links keep working: the previous slug is remembered and answers a permanent redirect (301 for GET/HEAD, 308 otherwise) to the current slug. Every `/api/v1/orgs/{org}/...` route is covered except the realtime WebSocket (`/api/v1/orgs/{org}/events/ws`), where an HTTP redirect is meaningless — reconnect against the current slug. That guarantee ends as soon as another organization claims the freed slug.

Because access tokens are scoped to an organization slug, a rename response also carries a freshly minted session (`accessToken`, `refreshToken`, `expiresIn`, `tokenType`) for the new slug; the caller must adopt it or every subsequent request will be refused with 403. Other live sessions self-heal on their next token refresh.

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
| `name` | string | no | Display name. Must not be blank. |
| `slug` | string | no | New URL slug, 3-20 characters, lowercase alphanumeric with hyphens. Must not be held by another live organization; a slug held only as another organization's previous slug is claimable. |
| `logoUrl` | string, nullable | no | Absolute http(s) URL of the logo. Null or an empty string clears it. Relative paths are rejected — an uploaded logo is set through `POST /api/v1/orgs/{org}/logo`, not here. |

## Responses

### 200

Updated organization profile

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | yes |  |
| `slug` | string | yes | The organization's current slug. |
| `name` | string | yes |  |
| `logoUrl` | string, nullable | yes |  |
| `previousSlug` | string | no | The slug that was just freed by a rename. It keeps redirecting to `slug` until another organization claims it. Absent when the slug did not change. |
| `accessToken` | string | no | Access token scoped to the new slug. Present only when the slug changed — the caller's previous token is scoped to the old slug and is refused against the new one. |
| `refreshToken` | string | no |  |
| `expiresIn` | integer | no | Access token lifetime in seconds. |
| `tokenType` | string | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 409

The requested slug is already taken by a live organization

Body: an `Error` object (`title`, `code`, `detail`).

### 422

Validation error

Body: an `Error` object (`title`, `code`, `detail`).
