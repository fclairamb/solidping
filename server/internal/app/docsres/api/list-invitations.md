# List pending invitations

`GET /api/v1/orgs/{org}/invitations`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Responses

### 200

List of pending invitations

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of InviteListItem | no |  |
| `data[].uid` | string (uuid) | yes |  |
| `data[].email` | string (email) | yes |  |
| `data[].role` | string | yes |  |
| `data[].expiresAt` | string (date-time) | no |  |
| `data[].createdAt` | string (date-time) | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
