# Soft delete check

`DELETE /api/v1/orgs/{org}/checks/{checkUid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `checkUid` | path | string | yes | Check UID (UUID) or slug |

## Responses

### 204

Check deleted

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 409

Check has active incidents

Body: an `Error` object (`title`, `code`, `detail`).
