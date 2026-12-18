# Cancel a pending job

`DELETE /api/v1/orgs/{org}/jobs/{uid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Job UID |

## Responses

### 204

Job cancelled

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
