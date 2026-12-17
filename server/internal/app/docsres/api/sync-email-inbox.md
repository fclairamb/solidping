# Trigger an email-inbox sync

`POST /api/v1/system/email-inbox/sync`

Runs one immediate sync pass over the configured JMAP inbox. Super-admin only.

## Authentication

`Authorization: Bearer <token>`.

## Responses

### 200

Sync result

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `ok` | boolean | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
