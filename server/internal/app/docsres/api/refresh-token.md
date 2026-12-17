# Refresh access token

`POST /api/v1/auth/refresh`

## Authentication

None, public endpoint.

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `refreshToken` | string | yes |  |

## Responses

### 200

Token refreshed

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `accessToken` | string | no |  |
| `expiresIn` | integer | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).
