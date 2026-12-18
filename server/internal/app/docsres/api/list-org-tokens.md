# List user's tokens for an organization

`GET /api/v1/orgs/{org}/tokens`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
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
