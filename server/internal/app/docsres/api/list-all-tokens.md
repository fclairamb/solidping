# List all user's tokens across orgs

`GET /api/v1/auth/tokens`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `type` | query | string | no | Filter by token type |

## Responses

### 200

List of tokens

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of Token | no |  |
| `data[].uid` | string (uuid) | no |  |
| `data[].name` | string | no |  |
| `data[].orgSlug` | string | no | Organization slug the token belongs to. |
| `data[].createdAt` | string (date-time) | no |  |
| `data[].lastUsedAt` | string (date-time) | no |  |
| `data[].expiresAt` | string (date-time) | no |  |
