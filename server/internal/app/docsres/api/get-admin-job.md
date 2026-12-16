# Get a background job (admin)

`GET /api/v1/orgs/{org}/admin/jobs/{uid}`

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
| `data` | AdminJob | no | A background-jobs queue row as returned by the admin/system views. |
| `data.uid` | string (uuid) | no |  |
| `data.organizationUid` | string (uuid), nullable | no | Owning org, or null for system jobs. |
| `data.type` | string | no |  |
| `data.config` | object | no |  |
| `data.retryCount` | integer | no |  |
| `data.scheduledAt` | string (date-time) | no |  |
| `data.status` | string | no | One of: `pending`, `running`, `success`, `retried`, `failed`. |
| `data.output` | object | no |  |
| `data.previousJobUid` | string (uuid), nullable | no |  |
| `data.createdAt` | string (date-time) | no |  |
| `data.updatedAt` | string (date-time) | no |  |
| `data.deletedAt` | string (date-time), nullable | no |  |

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
