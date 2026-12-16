# List email suppressions

`GET /api/v1/orgs/{org}/email-suppressions`

Org admin (or owner) only. Viewers and `user` members get 403 FORBIDDEN.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Responses

### 200

List of email suppressions

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of EmailSuppression | no |  |
| `data[].uid` | string (uuid) | yes |  |
| `data[].email` | string | yes |  |
| `data[].checkUid` | string | no |  |
| `data[].checkName` | string | no |  |
| `data[].source` | string | yes |  |
| `data[].createdAt` | string (date-time) | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
