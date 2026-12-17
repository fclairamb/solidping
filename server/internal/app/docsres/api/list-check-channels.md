# List channels bound to a check

`GET /api/v1/orgs/{org}/checks/{check}/channels`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `check` | path | string | yes | Check uid or slug |

## Responses

### 200

Channels bound to the check

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of CheckChannel | no |  |
| `data[].uid` | string (uuid) | yes |  |
| `data[].type` | string | yes |  |
| `data[].name` | string | yes |  |
| `data[].enabled` | boolean | yes |  |
| `data[].isDefault` | boolean | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
