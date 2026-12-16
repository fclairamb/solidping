# Send a test email

`POST /api/v1/system/test-email`

Sends a test email to the given recipient using the currently saved SMTP parameters, and reports whether the send succeeded. Super-admin only.

## Authentication

`Authorization: Bearer <token>`.

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `recipient` | string | yes | Destination email address for the test message. |

## Responses

### 200

Test email result

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `sent` | boolean | yes | Whether the test email was sent. |
| `message` | string | yes | Human-readable detail (why it failed, or a success note). |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
