# Create or rotate an organization parameter

`PUT /api/v1/orgs/{org}/parameters/{key}`

Creates the parameter, or replaces its value (rotation — the key and every `${param:KEY}` reference to it are unchanged). Keys must match `^[a-z][a-z0-9_.-]{0,63}$`. Only the `sp.` prefix is refused (400); it is reserved for SolidPing. No other name is forbidden: an organization's parameters are stored in a namespace of their own, so a key can never collide with, overwrite or read SolidPing's per-organization configuration — even when it is spelled the same. Admin only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `key` | path | string | yes | Parameter key |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `value` | string | yes | The value to store (max 8 KiB) |
| `secret` | boolean | no | Withhold the value from every read. Defaults to true — a parameter exists to hold something worth not committing. |

## Responses

### 200

Parameter created or rotated

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `key` | string | yes | Parameter key. |
| `value` | string | no | The stored value. ABSENT — not blanked — when the parameter is secret: a secret parameter is write-only, and no endpoint returns its value. |
| `secret` | boolean | yes | Whether the value is withheld from every read. |
| `updatedAt` | string (date-time) | yes |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
