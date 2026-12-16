# Set a system parameter

`PUT /api/v1/system/parameters/{key}`

Creates or updates a system parameter value.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `key` | path | string | yes | Parameter key |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `value` | any | no | The parameter value to set. |
| `secret` | boolean | no | Whether this is a secret parameter (optional, defaults to false) |

## Responses

### 200

Parameter updated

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
