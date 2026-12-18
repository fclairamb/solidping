# Get job details

`GET /api/v1/orgs/{org}/jobs/{uid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Job UID |

## Responses

### 200

Job details

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | Job | no |  |
| `data.uid` | string (uuid) | no |  |
| `data.organizationUid` | string (uuid) | no |  |
| `data.type` | string | no |  |
| `data.config` | object | no |  |
| `data.status` | string | no | One of: `pending`, `running`, `completed`, `failed`, `cancelled`. |
| `data.createdAt` | string (date-time) | no |  |
| `data.startedAt` | string (date-time) | no |  |
| `data.completedAt` | string (date-time) | no |  |
| `data.result` | object | no |  |

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
