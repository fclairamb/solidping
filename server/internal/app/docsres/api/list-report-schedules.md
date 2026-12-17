# List scheduled uptime reports

`GET /api/v1/orgs/{org}/report-schedules`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Responses

### 200

List of report schedules

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of ReportSchedule | no |  |
| `data[].uid` | string | no |  |
| `data[].name` | string | no |  |
| `data[].frequency` | string | no | One of: `weekly`, `monthly`. |
| `data[].timezone` | string | no |  |
| `data[].recipients` | array of string | no | PII — returned only to the organization's own admins. |
| `data[].checkUids` | array of string | no |  |
| `data[].checkGroupUids` | array of string | no |  |
| `data[].includeSlos` | boolean | no |  |
| `data[].enabled` | boolean | no |  |
| `data[].lastPeriodStart` | string (date-time) | no |  |
| `data[].lastRunAt` | string (date-time) | no |  |
| `data[].createdAt` | string (date-time) | no |  |
| `data[].updatedAt` | string (date-time) | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
