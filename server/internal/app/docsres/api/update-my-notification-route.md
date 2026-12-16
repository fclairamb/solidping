# Update one of the caller's notification routes

`PATCH /api/v1/orgs/{org}/users/me/notification-routes/{routeUid}`

Toggle the enabled flag and/or reorder the full route list.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `routeUid` | path | string | yes | Notification route UID |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `enabled` | boolean | no |  |
| `routeUids` | array of string | no | Full ordered list of route UIDs for a reorder. |

## Responses

### 200

Updated notification route

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string | yes |  |
| `enabled` | boolean | yes |  |
| `position` | integer | yes |  |
| `contact` | NotificationContact | yes |  |
| `contact.uid` | string | yes |  |
| `contact.type` | string | yes |  |
| `contact.value` | string | yes |  |
| `contact.label` | string | yes |  |
| `contact.verifiedAt` | string (date-time) | no |  |
| `createdAt` | string (date-time) | yes |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
