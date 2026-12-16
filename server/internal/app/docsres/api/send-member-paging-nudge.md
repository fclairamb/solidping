# Email a member asking them to set up their paging

`POST /api/v1/orgs/{org}/members/{uid}/paging-nudge`

Sends a "set up your alert notifications" email with a link to the member's own notification settings. Carries no contact data and no verification code. Admin only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Member UID |

## Responses

### 204

Nudge sent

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
