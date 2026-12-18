# List a user's notification deliveries

`GET /api/v1/orgs/{org}/users/{uid}/notifications`

Admins may query any user; non-admin members may only query themselves (403 otherwise).

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string | yes | User UID |
| `status` | query | string | no | Filter by delivery status (e.g. sent, failed, skipped) |
| `connectionUid` | query | string | no | Filter by connection (channel) UID |
| `limit` | query | integer | no | Maximum rows to return (default 100) |
| `before` | query | string (date-time) | no | Only rows created strictly before this RFC3339 timestamp |

## Responses

### 200

List of notification deliveries

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of Notification | no |  |
| `data[].uid` | string | no |  |
| `data[].incidentUid` | string | no |  |
| `data[].eventType` | string | no |  |
| `data[].source` | string | no |  |
| `data[].stepUid` | string | no |  |
| `data[].repeatIndex` | integer | no |  |
| `data[].channelType` | string | no |  |
| `data[].status` | string | no |  |
| `data[].skipReason` | string | no |  |
| `data[].error` | string | no |  |
| `data[].messageId` | string | no |  |
| `data[].createdAt` | string (date-time) | no |  |
| `data[].sentAt` | string (date-time) | no |  |
| `data[].user` | NotificationUser | no |  |
| `data[].user.uid` | string | no |  |
| `data[].user.name` | string | no |  |
| `data[].connection` | NotificationConnection | no |  |
| `data[].connection.uid` | string | no |  |
| `data[].connection.name` | string | no |  |
| `data[].connection.type` | string | no |  |
| `data[].incident` | NotificationIncident | no |  |
| `data[].incident.uid` | string | no |  |
| `data[].incident.title` | string | no |  |
| `data[].incident.state` | string | no |  |
| `data[].incident.startedAt` | string (date-time) | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
