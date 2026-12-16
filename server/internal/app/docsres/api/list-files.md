# List stored files

`GET /api/v1/orgs/{org}/files`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `q` | query | string | no | Filter by filename substring |
| `limit` | query | integer | no | Maximum results (1-200, default 50) |
| `offset` | query | integer | no | Result offset |

## Responses

### 200

List of files

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of FileResponse | yes |  |
| `data[].uid` | string (uuid) | yes |  |
| `data[].organizationUid` | string | yes |  |
| `data[].name` | string | yes |  |
| `data[].mimeType` | string | yes |  |
| `data[].size` | integer (int64) | yes |  |
| `data[].createdBy` | string | no |  |
| `data[].createdAt` | string (date-time) | yes |  |
| `total` | integer (int64) | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
