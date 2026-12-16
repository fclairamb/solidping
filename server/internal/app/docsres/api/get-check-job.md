# Get a check-schedule job (admin)

`GET /api/v1/orgs/{org}/check-jobs/{uid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Check-schedule job UID |

## Responses

### 200

Check job details

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | CheckJobView | no | A redacted check_jobs scheduler row. Secret values are never included, only encrypted key names. |
| `data.uid` | string (uuid) | no |  |
| `data.organizationUid` | string (uuid) | no |  |
| `data.checkUid` | string (uuid) | no |  |
| `data.checkName` | string, nullable | no |  |
| `data.region` | string, nullable | no |  |
| `data.type` | string | no |  |
| `data.config` | object | no |  |
| `data.encryptedKeys` | array of string | no |  |
| `data.encrypted` | boolean | no |  |
| `data.periodSeconds` | integer (int64) | no |  |
| `data.scheduledAt` | string (date-time), nullable | no |  |
| `data.leaseWorkerUid` | string, nullable | no |  |
| `data.leaseExpiresAt` | string (date-time), nullable | no |  |
| `data.leaseStarts` | integer | no |  |
| `data.updatedAt` | string (date-time) | no |  |
| `data.state` | string | no | One of: `idle`, `inFlight`, `stalled`, `crashLooping`. |

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
