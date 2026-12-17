# Send a test notification through one of the caller's routes

`POST /api/v1/orgs/{org}/users/me/notification-routes/{routeUid}/test`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `routeUid` | path | string | yes | Notification route UID |

## Responses

### 204

Test notification dispatched

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 422

Validation error

Body: an `Error` object (`title`, `code`, `detail`).
