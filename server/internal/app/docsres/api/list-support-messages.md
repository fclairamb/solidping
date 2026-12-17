# List a thread's messages

`GET /api/v1/support/threads/{uid}/messages`

Chronological order, oldest first. Super-admin only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `uid` | path | string | yes |  |
| `limit` | query | integer | no | Default: `200`. |

## Responses

### 200

Support messages

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of SupportMessage | yes |  |
| `data[].uid` | string | yes |  |
| `data[].threadUid` | string | yes |  |
| `data[].channel` | string | yes |  |
| `data[].direction` | string | yes | One of: `inbound`, `outbound`. |
| `data[].body` | string | yes | Attacker-influenced free text. Never render it as HTML. |
| `data[].truncated` | boolean | no | True when the body exceeded the stored-body cap and was cut. |
| `data[].rawType` | string | yes | One of: `text`, `image`, `audio`, `video`, `document`, `location`, `sticker`, `unsupported`. |
| `data[].externalId` | string, nullable | no |  |
| `data[].authorUid` | string, nullable | no | The super admin who sent an outbound reply. |
| `data[].delivery` | object, nullable | no |  |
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
