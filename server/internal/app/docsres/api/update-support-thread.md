# Update a support thread

`PATCH /api/v1/support/threads/{uid}`

Change the operator-set status or the subject. Super-admin only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `uid` | path | string | yes |  |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `status` | string | no | One of: `open`, `pending`, `closed`. |
| `subject` | string | no |  |

## Responses

### 200

Updated thread

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string | yes |  |
| `channel` | string | yes | One of: `whatsapp`, `telegram`, `sms`, `slack`, `discord`, `email`. |
| `channelIdentity` | string | yes | E.164 number, Telegram chat id, Slack/Discord user id. |
| `subject` | string | yes |  |
| `status` | string | yes | Set by the operator, deliberately. Not the reply window. One of: `open`, `pending`, `closed`. |
| `organizationUid` | string, nullable | no | Attribution only. Recorded when the sender resolves to a verified user contact; it does NOT grant that organization visibility of the thread. |
| `userUid` | string, nullable | no |  |
| `lastMessageAt` | string (date-time) | yes |  |
| `lastInboundAt` | string (date-time), nullable | no |  |
| `unreadCount` | integer | yes |  |
| `createdAt` | string (date-time) | no |  |
| `updatedAt` | string (date-time) | no |  |
| `replyWindow` | SupportReplyWindow | no | Whether a free-form reply can be sent RIGHT NOW. Derived from the last inbound message's timestamp and the channel's rule at read time, never stored — so it cannot go stale. This is a different axis from `status`: a thread can be open (unanswered) and yet expired (WhatsApp will no longer accept a free-form reply), which is exactly the state an operator most needs to see. |
| `replyWindow.expires` | boolean | yes | Whether this channel has a window at all. Only WhatsApp does. |
| `replyWindow.open` | boolean | yes |  |
| `replyWindow.expiresAt` | string (date-time), nullable | no |  |
| `replyWindow.reason` | string | no | Operator-facing explanation of a closed window. |
| `replyWindow.costsMoney` | boolean | yes | True for channels billed per reply (SMS). |
| `canReply` | boolean | no | Whether a reply can be routed back to THIS thread right now. Resolved per thread from local routing state — a stored Slack connection for the thread's workspace, a Discord channel id, an SMS sender for the attributed org — never by calling the provider. A registered adapter is not enough: a Slack workspace whose app was installed outside SolidPing sends messages we capture and holds no token we can answer with, and reports false here. |
| `canReplyReason` | string | no | Why canReply is false, in operator-facing terms. Absent when the thread is answerable. The dashboard renders this in place of the reply box. |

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
