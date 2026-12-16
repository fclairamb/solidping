# Update a scheduled uptime report

`PATCH /api/v1/orgs/{org}/report-schedules/{uid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Report schedule UID |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `name` | string | yes |  |
| `frequency` | string | no | One of: `weekly`, `monthly`. |
| `timezone` | string | no |  |
| `recipients` | array of string (email) | no |  |
| `checkUids` | array of string | no |  |
| `checkGroupUids` | array of string | no |  |
| `includeSlos` | boolean | no |  |
| `enabled` | boolean | no |  |

## Responses

### 200

Report schedule updated

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string | no |  |
| `name` | string | no |  |
| `frequency` | string | no | One of: `weekly`, `monthly`. |
| `timezone` | string | no |  |
| `recipients` | array of string | no | PII — returned only to the organization's own admins. |
| `checkUids` | array of string | no |  |
| `checkGroupUids` | array of string | no |  |
| `includeSlos` | boolean | no |  |
| `enabled` | boolean | no |  |
| `lastPeriodStart` | string (date-time) | no |  |
| `lastRunAt` | string (date-time) | no |  |
| `createdAt` | string (date-time) | no |  |
| `updatedAt` | string (date-time) | no |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
