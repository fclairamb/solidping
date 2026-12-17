# Send a sample notification through a channel

`POST /api/v1/orgs/{org}/channels/{uid}/test`

Sends a sample notification through the channel to verify it is wired correctly. Always returns 200 for a notifiable channel; inspect the `success` field to know whether delivery worked. Returns 400 for data-source-only channel types.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Channel (connection) UID |

## Responses

### 200

Test delivery outcome

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `success` | boolean | yes |  |
| `statusCode` | integer | yes | HTTP status for HTTP-based channels; 0 otherwise. |
| `durationMs` | integer (int64) | yes |  |
| `error` | string | no |  |
| `detail` | string | no | Optional human-readable success note. |
| `code` | string | no | Set when nothing was sent because a required setting is missing (a configuration error, not a delivery failure). One of: `INTEGRATION_MISCONFIGURED`. |
| `missingSetting` | string | no | Human name of the missing setting (e.g. "API token") when code is INTEGRATION_MISCONFIGURED. Example: `"API token"`. |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
