# Get an organization parameter

`GET /api/v1/orgs/{org}/parameters/{key}`

Returns one parameter. A secret parameter comes back as key, flag and timestamp, with no value. Admin only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `key` | path | string | yes | Parameter key |

## Responses

### 200

Organization parameter

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `key` | string | yes | Parameter key. |
| `value` | string | no | The stored value. ABSENT — not blanked — when the parameter is secret: a secret parameter is write-only, and no endpoint returns its value. |
| `secret` | boolean | yes | Whether the value is withheld from every read. |
| `updatedAt` | string (date-time) | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
