# Look up a pending device authorization request by user code

`GET /api/v1/auth/device/consent`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `userCode` | query | string | yes | The short user code, in any spelling (case and dash insensitive) |

## Responses

### 200

The pending request

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `clientName` | string | yes |  |
| `userCode` | string | yes |  |
| `status` | string | yes | One of: `pending`, `approved`, `denied`. |
| `expiresAt` | string (date-time) | yes |  |
| `requestedAt` | string (date-time) | yes | When the device-authorization request was opened. |
| `requesterIp` | string | no | IP that opened the request (trusted-proxy resolution). Absent for requests opened before it was recorded. |
| `requesterUserAgent` | string | no | Short summary of the requesting client's User-Agent. Absent when none was sent. |
| `approverIp` | string | no | IP of the caller of this endpoint, for a "different network" hint. |

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
