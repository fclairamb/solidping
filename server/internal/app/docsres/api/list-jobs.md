# List jobs

`GET /api/v1/orgs/{org}/jobs`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `type` | query | string | no | Filter by job type |
| `status` | query | string | no | Filter by job status |

## Responses

### 200

List of jobs

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of Job | no |  |
| `data[].uid` | string (uuid) | no |  |
| `data[].organizationUid` | string (uuid) | no |  |
| `data[].type` | string | no |  |
| `data[].config` | object | no |  |
| `data[].status` | string | no | One of: `pending`, `running`, `completed`, `failed`, `cancelled`. |
| `data[].createdAt` | string (date-time) | no |  |
| `data[].startedAt` | string (date-time) | no |  |
| `data[].completedAt` | string (date-time) | no |  |
| `data[].result` | object | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).
