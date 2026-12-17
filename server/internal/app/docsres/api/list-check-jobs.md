# List check-schedule jobs (admin)

`GET /api/v1/orgs/{org}/check-jobs`

Admin-gated list of the check_jobs scheduler rows. Encrypted secret values are never returned.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `limit` | query | integer | no | Maximum number of rows to return (1-200) |
| `offset` | query | integer | no | Number of rows to skip |

## Responses

### 200

List of check jobs

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of CheckJobView | no |  |
| `data[].uid` | string (uuid) | no |  |
| `data[].organizationUid` | string (uuid) | no |  |
| `data[].checkUid` | string (uuid) | no |  |
| `data[].checkName` | string, nullable | no |  |
| `data[].region` | string, nullable | no |  |
| `data[].type` | string | no |  |
| `data[].config` | object | no |  |
| `data[].encryptedKeys` | array of string | no |  |
| `data[].encrypted` | boolean | no |  |
| `data[].periodSeconds` | integer (int64) | no |  |
| `data[].scheduledAt` | string (date-time), nullable | no |  |
| `data[].leaseWorkerUid` | string, nullable | no |  |
| `data[].leaseExpiresAt` | string (date-time), nullable | no |  |
| `data[].leaseStarts` | integer | no |  |
| `data[].updatedAt` | string (date-time) | no |  |
| `data[].state` | string | no | One of: `idle`, `inFlight`, `stalled`, `crashLooping`. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
