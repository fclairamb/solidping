# List support threads

`GET /api/v1/support/threads`

Returns captured support conversations, most recent activity first. Super-admin only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `status` | query | string | no | One of: `open`, `pending`, `closed`. |
| `channel` | query | string | no | One of: `whatsapp`, `telegram`, `sms`, `slack`, `discord`, `email`. |
| `q` | query | string | no | Case-insensitive substring match on subject or channel identity |
| `limit` | query | integer | no | Default: `50`. |

## Responses

### 200

Support threads

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of SupportThread | yes |  |
| `data[].uid` | string | yes |  |
| `data[].channel` | string | yes | One of: `whatsapp`, `telegram`, `sms`, `slack`, `discord`, `email`. |
| `data[].channelIdentity` | string | yes | E.164 number, Telegram chat id, Slack/Discord user id. |
| `data[].subject` | string | yes |  |
| `data[].status` | string | yes | Set by the operator, deliberately. Not the reply window. One of: `open`, `pending`, `closed`. |
| `data[].organizationUid` | string, nullable | no | Attribution only. Recorded when the sender resolves to a verified user contact; it does NOT grant that organization visibility of the thread. |
| `data[].userUid` | string, nullable | no |  |
| `data[].lastMessageAt` | string (date-time) | yes |  |
| `data[].lastInboundAt` | string (date-time), nullable | no |  |
| `data[].unreadCount` | integer | yes |  |
| `data[].createdAt` | string (date-time) | no |  |
| `data[].updatedAt` | string (date-time) | no |  |
| `data[].replyWindow` | SupportReplyWindow | no | Whether a free-form reply can be sent RIGHT NOW. Derived from the last inbound message's timestamp and the channel's rule at read time, never stored — so it cannot go stale. This is a different axis from `status`: a thread can be open (unanswered) and yet expired (WhatsApp will no longer accept a free-form reply), which is exactly the state an operator most needs to see. |
| `data[].replyWindow.expires` | boolean | yes | Whether this channel has a window at all. Only WhatsApp does. |
| `data[].replyWindow.open` | boolean | yes |  |
| `data[].replyWindow.expiresAt` | string (date-time), nullable | no |  |
| `data[].replyWindow.reason` | string | no | Operator-facing explanation of a closed window. |
| `data[].replyWindow.costsMoney` | boolean | yes | True for channels billed per reply (SMS). |
| `data[].canReply` | boolean | no | Whether a reply can be routed back to THIS thread right now. Resolved per thread from local routing state — a stored Slack connection for the thread's workspace, a Discord channel id, an SMS sender for the attributed org — never by calling the provider. A registered adapter is not enough: a Slack workspace whose app was installed outside SolidPing sends messages we capture and holds no token we can answer with, and reports false here. |
| `data[].canReplyReason` | string | no | Why canReply is false, in operator-facing terms. Absent when the thread is answerable. The dashboard renders this in place of the reply box. |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
