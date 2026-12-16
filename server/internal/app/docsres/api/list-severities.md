# List severities

`GET /api/v1/orgs/{org}/severities`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Responses

### 200

List of severities

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of Severity | no |  |
| `data[].uid` | string (uuid) | yes |  |
| `data[].slug` | string | yes |  |
| `data[].name` | string | yes |  |
| `data[].description` | string | no |  |
| `data[].channels` | array of string | yes |  |
| `data[].isDefault` | boolean | yes |  |
| `data[].createdAt` | string (date-time) | yes |  |
| `data[].updatedAt` | string (date-time) | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
