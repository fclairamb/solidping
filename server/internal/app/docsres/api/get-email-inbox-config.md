# Get the email-inbox (JMAP) configuration

`GET /api/v1/system/email-inbox/config`

Returns the saved JMAP inbox configuration with the password elided. Super-admin only.

## Authentication

`Authorization: Bearer <token>`.

## Responses

### 200

Email-inbox configuration

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `enabled` | boolean | no |  |
| `sessionUrl` | string | no |  |
| `username` | string | no |  |
| `addressDomain` | string | no |  |
| `mailboxName` | string | no |  |
| `processedMailboxName` | string | no |  |
| `pollIntervalSeconds` | integer | no |  |
| `processedRetentionDays` | integer | no |  |
| `failedRetentionDays` | integer | no |  |
| `rewriteBaseUrl` | string | no |  |
| `passwordSet` | boolean | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
