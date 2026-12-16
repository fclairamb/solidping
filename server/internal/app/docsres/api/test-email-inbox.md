# Test the email-inbox connection

`POST /api/v1/system/email-inbox/test`

Connects to the configured JMAP inbox and lists its resolved mailboxes. Super-admin only.

## Authentication

`Authorization: Bearer <token>`.

## Responses

### 200

Test result

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `ok` | boolean | no |  |
| `mailboxes` | array of string | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
