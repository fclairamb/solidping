# List all system parameters

`GET /api/v1/system/parameters`

Returns all system-wide configuration parameters. Secret values are masked.

## Authentication

`Authorization: Bearer <token>`.

## Responses

### 200

List of system parameters

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of SystemParameter | no |  |
| `data[].key` | string | no | Parameter key. |
| `data[].value` | any | no | Parameter value (masked with "******" for secrets) |
| `data[].secret` | boolean | no | Whether this is a secret parameter. |
| `data[].updatedAt` | string (date-time) | no | When the parameter was last updated. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
