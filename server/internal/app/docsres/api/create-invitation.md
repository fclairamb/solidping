# Create an invitation

`POST /api/v1/orgs/{org}/invitations`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `email` | string (email) | yes |  |
| `role` | string | no | Member role granted on acceptance (default `user`). `viewer` is read-only and enforced as such: every state-changing request is refused with 403 FORBIDDEN — a viewer reads everything and changes nothing, except their own notification settings and their own API tokens. One of: `admin`, `user`, `viewer`. |
| `expiresIn` | string | no | Invitation lifetime (default 24h) One of: `1h`, `6h`, `12h`, `24h`, `48h`, `1w`. |
| `app` | string | no | Legacy selector, kept for backwards compatibility. Both values now produce the same link into the one remaining dashboard (/d); the retired `dash` application no longer exists. One of: `dash0`, `dash`. |

## Responses

### 201

Invitation created

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | yes |  |
| `token` | string | yes |  |
| `email` | string (email) | yes |  |
| `role` | string | yes |  |
| `inviteUrl` | string | yes |  |
| `expiresAt` | string (date-time) | yes |  |
| `emailSent` | boolean | yes | Whether the invitation email was queued for delivery — NOT confirmation it reached an inbox, since delivery is async. False when email sending is disabled on this instance, or when enqueueing the job failed; the invite link (inviteUrl) is then the only channel. |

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
