# List maintenance windows

`GET /api/v1/orgs/{org}/maintenance-windows`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `status` | query | string | no | Filter by lifecycle status (active, upcoming, past) |
| `limit` | query | integer | no | Maximum results (1-100) |

## Responses

### 200

List of maintenance windows

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of MaintenanceWindow | no |  |
| `data[].uid` | string (uuid) | yes |  |
| `data[].slug` | string | no | Optional per-organization-unique manifest key set by `sp apply`. |
| `data[].managedBy` | string | no | Name of the `sp apply` manifest that owns this window. |
| `data[].title` | string | yes |  |
| `data[].description` | string | no |  |
| `data[].startAt` | string (date-time) | yes |  |
| `data[].endAt` | string (date-time) | yes |  |
| `data[].recurrence` | string | yes | One of: none, daily, weekly, monthly. |
| `data[].recurrenceEnd` | string (date-time) | no |  |
| `data[].createdBy` | string | no |  |
| `data[].statusPageUids` | array of string (uuid) | no | Status pages the window is published on (title, description and schedule become public there). Empty means internal. |
| `data[].notifySubscribers` | boolean | no | Mail the subscribers of the selected pages once, when the window is published (not at start or end). |
| `data[].subscribersNotifiedAt` | string (date-time) | no | When the one-shot notification was sent; absent until then. |
| `data[].status` | string | yes | Server-computed lifecycle: active, upcoming, past. |
| `data[].nextOccurrences` | array of MaintenanceWindowOccurrence | yes |  |
| `data[].nextOccurrences[].startAt` | string (date-time) | yes |  |
| `data[].nextOccurrences[].endAt` | string (date-time) | yes |  |
| `data[].createdAt` | string (date-time) | yes |  |
| `data[].updatedAt` | string (date-time) | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
