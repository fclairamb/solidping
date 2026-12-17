# Delete a team

`DELETE /api/v1/orgs/{org}/teams/{team}`

Deletes the team, its members and its links. The rights it gave end at once. Admin only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `team` | path | string | yes | Team UID or slug |

## Responses

### 204

Team deleted

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
