# Get a system parameter

`GET /api/v1/system/parameters/{key}`

Returns a single system parameter by key. Secret values are masked.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `key` | path | string | yes | Parameter key |

## Responses

### 200

System parameter

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `key` | string | no | Parameter key. |
| `value` | any | no | Parameter value (masked with "******" for secrets) |
| `secret` | boolean | no | Whether this is a secret parameter. |
| `updatedAt` | string (date-time) | no | When the parameter was last updated. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
