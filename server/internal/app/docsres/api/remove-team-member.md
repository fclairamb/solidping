# Remove a member from a team

`DELETE /api/v1/orgs/{org}/teams/{team}/members/{userUid}`

Admin only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `team` | path | string | yes | Team UID or slug |
| `userUid` | path | string (uuid) | yes |  |

## Responses

### 204

Member removed

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
