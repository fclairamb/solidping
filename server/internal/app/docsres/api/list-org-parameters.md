# List organization parameters

`GET /api/v1/orgs/{org}/parameters`

Returns the organization's own parameters — the values a config-as-code manifest references as `${param:KEY}`. Secret parameters are listed without their value; there is no endpoint that returns one. Admin only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Responses

### 200

List of organization parameters

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of OrgParameter | no |  |
| `data[].key` | string | yes | Parameter key. |
| `data[].value` | string | no | The stored value. ABSENT — not blanked — when the parameter is secret: a secret parameter is write-only, and no endpoint returns its value. |
| `data[].secret` | boolean | yes | Whether the value is withheld from every read. |
| `data[].updatedAt` | string (date-time) | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
