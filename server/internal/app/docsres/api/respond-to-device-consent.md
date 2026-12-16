# Approve or deny a pending device authorization request

`POST /api/v1/auth/device/consent`

## Authentication

`Authorization: Bearer <token>`.

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `userCode` | string | yes |  |
| `org` | string | no | Slug of the organization the approved token is scoped to. Defaults to the approving session's organization when omitted. |
| `approve` | boolean | no |  |

## Responses

### 200

Decision recorded

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `approved` | boolean | no |  |

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 409

The request was already approved or denied
