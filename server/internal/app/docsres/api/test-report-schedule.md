# Queue a test report for the caller

`POST /api/v1/orgs/{org}/report-schedules/{uid}/test`

Validates the request, then queues a background job that renders the report for the period that most recently closed and mails it to the authenticated caller (or to `recipient`). It answers at once with the job uid. It never fans out to the schedule's recipient list. Returns 409 instead of 202 when the resolved recipient is on the organization's suppression list, since nothing is queued in that case.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Report schedule UID |

## Request body

Optional.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `recipient` | string (email) | no |  |

## Responses

### 202

Test report job queued

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `jobUid` | string | yes |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 409

Resource conflict

Body: an `Error` object (`title`, `code`, `detail`).
