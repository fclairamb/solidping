# Add a notification contact (and its route) for the caller

`POST /api/v1/orgs/{org}/users/me/notification-contacts`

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
| `type` | string | yes | Contact type (email, phone, whatsapp, slack_user, webpush, ...). `whatsapp` is deliberately distinct from `phone` even for the same number: verification proves WhatsApp reachability specifically and is Meta's required opt-in record. WhatsApp values must be E.164. `telegram` is **rejected** here with `VALIDATION_ERROR`: a Telegram contact's value is a chat id and there is no verification round-trip to catch a wrong one, so accepting one from a request body would let any user page a stranger. Use the connect-link endpoint instead. |
| `value` | string | yes |  |
| `label` | string | no |  |

## Responses

### 201

Contact added; the created route is returned

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string | yes |  |
| `enabled` | boolean | yes |  |
| `position` | integer | yes |  |
| `contact` | NotificationContact | yes |  |
| `contact.uid` | string | yes |  |
| `contact.type` | string | yes |  |
| `contact.value` | string | yes |  |
| `contact.label` | string | yes |  |
| `contact.verifiedAt` | string (date-time) | no |  |
| `createdAt` | string (date-time) | yes |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
