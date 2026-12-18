# List overrides on an on-call schedule

`GET /api/v1/orgs/{org}/on-call-schedules/{uid}/overrides`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | On-call schedule UID |
| `from` | query | string (date-time) | no | Only overrides ending after this instant (RFC3339) |
| `until` | query | string (date-time) | no | Only overrides starting before this instant (RFC3339) |

## Responses

### 200

List of overrides

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of OncallOverride | no |  |
| `data[].UID` | string (uuid) | yes |  |
| `data[].ScheduleUID` | string (uuid) | yes |  |
| `data[].UserUID` | string (uuid) | yes |  |
| `data[].StartAt` | string (date-time) | yes |  |
| `data[].EndAt` | string (date-time) | yes |  |
| `data[].Reason` | string, nullable | no |  |
| `data[].CreatedByUID` | string (uuid), nullable | no |  |
| `data[].CreatedAt` | string (date-time) | yes |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
