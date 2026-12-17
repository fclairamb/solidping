# Anonymous usage ping

`GET /api/v1/system/usage`

Returns whether the daily anonymous usage ping is on, where it goes, when the next one is due, the outcome of the last one, and the exact payload it sends (also when the ping is off, so an operator sees what they refuse). Never creates the install identity. Super-admin only.

## Authentication

`Authorization: Bearer <token>`.

## Responses

### 200

Usage ping state and payload

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `enabled` | boolean | yes |  |
| `disabledReason` | string | yes | One of opt_out, run_mode, dev_build; empty when enabled. |
| `endpoint` | string | yes |  |
| `optOutEnvVar` | string | yes |  |
| `nextPingAt` | string (date-time) | no |  |
| `lastSentAt` | string (date-time) | no |  |
| `lastStatus` | string | yes | ok, or error: <HTTP status or network error class>. |
| `payload` | object | yes | The exact ping payload (schemaVersion, installUid, date, version, context, metrics). |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
