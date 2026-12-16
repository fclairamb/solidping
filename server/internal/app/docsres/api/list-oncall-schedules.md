# List on-call schedules

`GET /api/v1/orgs/{org}/on-call-schedules`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Responses

### 200

List of on-call schedules

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of OncallSchedule | no |  |
| `data[].uid` | string (uuid) | yes |  |
| `data[].name` | string | yes |  |
| `data[].description` | string | no |  |
| `data[].timezone` | string | yes |  |
| `data[].rotationType` | string | yes | One of: daily, weekly. |
| `data[].handoffTime` | string | yes | Handoff time of day in HH:MM (24h) |
| `data[].handoffWeekday` | integer | no | 0 (Mon) .. 6 (Sun); only set for weekly rotation. |
| `data[].startAt` | string (date-time) | yes |  |
| `data[].icalEnabled` | boolean | yes |  |
| `data[].userUids` | array of string (uuid) | no |  |
| `data[].currentlyOnCall` | OncallUserRef | no |  |
| `data[].currentlyOnCall.uid` | string (uuid) | yes |  |
| `data[].currentlyOnCall.name` | string | yes |  |
| `data[].currentlyOnCall.email` | string | yes |  |
| `data[].createdAt` | string (date-time) | yes |  |
| `data[].updatedAt` | string (date-time) | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
