# Remove a dependency edge

`DELETE /api/v1/orgs/{org}/checks/{check}/dependencies/{uid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `check` | path | string | yes | Child check uid or slug |
| `uid` | path | string (uuid) | yes | Dependency edge uid |

## Responses

### 204

Dependency removed

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
