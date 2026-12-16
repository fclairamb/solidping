# Inspect an invitation by token

`GET /api/v1/auth/invite/{token}`

## Authentication

None, public endpoint.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `token` | path | string | yes | Invitation token |

## Responses

### 200

Public invitation info

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `orgName` | string | no |  |
| `orgSlug` | string | no |  |
| `role` | string | no | One of: `admin`, `user`, `viewer`. |
| `email` | string | no | Masked email address the invitation was sent to. |

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
