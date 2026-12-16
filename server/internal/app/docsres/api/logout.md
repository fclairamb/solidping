# Logout current session

`POST /api/v1/auth/logout`

## Authentication

`Authorization: Bearer <token>`.

## Request body

Optional.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `deleteAllTokens` | boolean | no |  |

## Responses

### 200

Logout successful

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `success` | boolean | no |  |
| `tokensDeleted` | integer | no |  |
| `message` | string | no |  |
