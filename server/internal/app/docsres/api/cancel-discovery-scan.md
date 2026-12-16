# Cancel a discovery scan

`POST /api/v1/orgs/{org}/discovery/scans/{jobUid}/cancel`

Admin only. Cancels the scan and drops every pending fan-out child chunk. Children already running finish naturally.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `jobUid` | path | string (uuid) | yes | Discovery scan job UID |

## Responses

### 204

Scan cancelled

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
