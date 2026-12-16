# Discord application setup values

`GET /api/v1/system/discord-setup`

Returns the redirect URIs and Interactions Endpoint URL to register in the Discord developer portal, derived from the server base URL. Super-admin only.

## Authentication

`Authorization: Bearer <token>`.

## Responses

### 200

Discord setup values

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `baseUrl` | string | no |  |
| `baseUrlIsDefault` | boolean | no |  |
| `loginRedirectUri` | string | no |  |
| `installRedirectUri` | string | no |  |
| `interactionsUrl` | string | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
