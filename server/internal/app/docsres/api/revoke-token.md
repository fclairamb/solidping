# Revoke API token

`DELETE /api/v1/auth/tokens/{tokenUid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `tokenUid` | path | string (uuid) | yes |  |

## Responses

### 204

Token revoked

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
