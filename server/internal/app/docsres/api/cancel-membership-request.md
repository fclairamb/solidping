# Cancel one of the caller's membership requests

`DELETE /api/v1/auth/membership-requests/{uid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `uid` | path | string (uuid) | yes | Membership request UID |

## Responses

### 204

Membership request cancelled

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
