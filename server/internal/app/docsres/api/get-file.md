# Get file metadata

`GET /api/v1/orgs/{org}/files/{uid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | File UID |

## Responses

### 200

File metadata

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | yes |  |
| `organizationUid` | string | yes |  |
| `name` | string | yes |  |
| `mimeType` | string | yes |  |
| `size` | integer (int64) | yes |  |
| `createdBy` | string | no |  |
| `createdAt` | string (date-time) | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
