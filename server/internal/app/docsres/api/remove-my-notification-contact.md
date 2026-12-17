# Remove one of the caller's notification contacts

`DELETE /api/v1/orgs/{org}/users/me/notification-contacts/{contactUid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `contactUid` | path | string | yes | Notification contact UID |

## Responses

### 204

Contact removed

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
