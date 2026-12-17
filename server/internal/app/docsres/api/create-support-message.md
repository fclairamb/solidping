# Reply to a support thread

`POST /api/v1/support/threads/{uid}/messages`

Sends the reply through the channel the thread arrived on AND records it. Returns 409 when the reply cannot be sent right now — a lapsed WhatsApp 24-hour window, a channel with no reply adapter, or a thread with no route back (an unconnected Slack workspace, a missing channel id, no SMS sender) — which is a refusal we make deliberately rather than a provider error surfaced after the fact. **Nothing is stored on a 409**: no send was attempted, so there is no attempt to record. Returns 202 when a send WAS attempted and the provider rejected it: that row is recorded with delivery.status = failed, so an operator is never left unsure whether the attempt happened, and it can be retried through the resend endpoint. Super-admin only.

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
| `body` | string | yes |  |

## Responses

### 201

Reply sent and recorded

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

Reply recorded but the provider send failed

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

### 409

Resource conflict

Body: an `Error` object (`title`, `code`, `detail`).
