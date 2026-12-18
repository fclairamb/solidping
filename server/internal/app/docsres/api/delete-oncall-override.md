# Delete an override

`DELETE /api/v1/orgs/{org}/on-call-schedules/{uid}/overrides/{overrideUid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | On-call schedule UID |
| `overrideUid` | path | string (uuid) | yes | On-call schedule override UID |

## Responses

### 204

Override deleted

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
