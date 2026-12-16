# Remove member from organization

`DELETE /api/v1/orgs/{org}/members/{uid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Member UID |

## Responses

### 204

Member removed

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 409

Cannot remove last admin

Body: an `Error` object (`title`, `code`, `detail`).
