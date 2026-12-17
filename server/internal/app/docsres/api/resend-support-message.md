# Resend a failed outbound reply

`POST /api/v1/support/threads/{uid}/messages/{messageUid}/resend`

Re-runs the reply pre-flight (window, then routing) and the provider send for an outbound message whose delivery failed, rewriting that message's delivery record in place rather than appending a second copy. Only a failed outbound message qualifies — resending a delivered reply would send the same text to a customer twice. Returns 409 when the thread still cannot be replied to, and 202 when the provider rejected the retry as well. Super-admin only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `uid` | path | string | yes |  |
| `messageUid` | path | string | yes |  |

## Responses

### 200

Reply sent and its delivery record updated

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string | yes |  |
| `threadUid` | string | yes |  |
| `channel` | string | yes |  |
| `direction` | string | yes | One of: `inbound`, `outbound`. |
| `body` | string | yes | Attacker-influenced free text. Never render it as HTML. |
| `truncated` | boolean | no | True when the body exceeded the stored-body cap and was cut. |
| `rawType` | string | yes | One of: `text`, `image`, `audio`, `video`, `document`, `location`, `sticker`, `unsupported`. |
| `externalId` | string, nullable | no |  |
| `authorUid` | string, nullable | no | The super admin who sent an outbound reply. |
| `delivery` | object, nullable | no |  |
| `createdAt` | string (date-time) | yes |  |

### 202

The retry was attempted and the provider rejected it again

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string | yes |  |
| `threadUid` | string | yes |  |
| `channel` | string | yes |  |
| `direction` | string | yes | One of: `inbound`, `outbound`. |
| `body` | string | yes | Attacker-influenced free text. Never render it as HTML. |
| `truncated` | boolean | no | True when the body exceeded the stored-body cap and was cut. |
| `rawType` | string | yes | One of: `text`, `image`, `audio`, `video`, `document`, `location`, `sticker`, `unsupported`. |
| `externalId` | string, nullable | no |  |
| `authorUid` | string, nullable | no | The super admin who sent an outbound reply. |
| `delivery` | object, nullable | no |  |
| `createdAt` | string (date-time) | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 409

Resource conflict

Body: an `Error` object (`title`, `code`, `detail`).
