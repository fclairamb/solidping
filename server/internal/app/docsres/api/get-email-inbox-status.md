# Get the email-inbox connection status

`GET /api/v1/system/email-inbox/status`

Reports whether the email inbox is enabled and connected, the mode, the last sync time, the last error and the address domain. Super-admin only.

## Authentication

`Authorization: Bearer <token>`.

## Responses

### 200

Email-inbox status

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `enabled` | boolean | no |  |
| `connected` | boolean | no |  |
| `mode` | string | no |  |
| `lastSyncedAt` | string (date-time) | no |  |
| `lastError` | string | no |  |
| `addressDomain` | string | no |  |
| `accountId` | string | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
