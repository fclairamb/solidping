# Get an incident notification delivery by UID

`GET /api/v1/orgs/{org}/incidents/{uid}/notifications/{notifUid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Incident UID |
| `notifUid` | path | string | yes | Notification delivery UID |

## Responses

### 200

Notification delivery detail

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string | no |  |
| `incidentUid` | string | no |  |
| `eventType` | string | no |  |
| `source` | string | no |  |
| `stepUid` | string | no |  |
| `repeatIndex` | integer | no |  |
| `channelType` | string | no |  |
| `status` | string | no |  |
| `skipReason` | string | no |  |
| `error` | string | no |  |
| `messageId` | string | no |  |
| `createdAt` | string (date-time) | no |  |
| `sentAt` | string (date-time) | no |  |
| `user` | NotificationUser | no |  |
| `user.uid` | string | no |  |
| `user.name` | string | no |  |
| `connection` | NotificationConnection | no |  |
| `connection.uid` | string | no |  |
| `connection.name` | string | no |  |
| `connection.type` | string | no |  |
| `incident` | NotificationIncident | no |  |
| `incident.uid` | string | no |  |
| `incident.title` | string | no |  |
| `incident.state` | string | no |  |
| `incident.startedAt` | string (date-time) | no |  |
| `failedAt` | string (date-time) | no |  |
| `cancelledAt` | string (date-time) | no |  |
| `jobUid` | string | no |  |
| `deliveryDetails` | object | no | Structured per-attempt delivery artifacts. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
