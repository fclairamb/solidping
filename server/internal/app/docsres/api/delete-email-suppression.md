# Remove an email suppression (re-subscribe)

`DELETE /api/v1/orgs/{org}/email-suppressions/{uid}`

Org admin (or owner) only. Viewers and `user` members get 403 FORBIDDEN.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Email suppression UID |

## Responses

### 204

Suppression removed

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
