# List background jobs (admin)

`GET /api/v1/orgs/{org}/admin/jobs`

Admin-gated list of background jobs for the org, most-recent first.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `status` | query | string | no | Filter by job status |
| `type` | query | string | no | Filter by job type |
| `limit` | query | integer | no | Maximum number of rows to return (1-200) |
| `offset` | query | integer | no | Number of rows to skip |

## Responses

### 200

List of jobs

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of AdminJob | no |  |
| `data[].uid` | string (uuid) | no |  |
| `data[].organizationUid` | string (uuid), nullable | no | Owning org, or null for system jobs. |
| `data[].type` | string | no |  |
| `data[].config` | object | no |  |
| `data[].retryCount` | integer | no |  |
| `data[].scheduledAt` | string (date-time) | no |  |
| `data[].status` | string | no | One of: `pending`, `running`, `success`, `retried`, `failed`. |
| `data[].output` | object | no |  |
| `data[].previousJobUid` | string (uuid), nullable | no |  |
| `data[].createdAt` | string (date-time) | no |  |
| `data[].updatedAt` | string (date-time) | no |  |
| `data[].deletedAt` | string (date-time), nullable | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
