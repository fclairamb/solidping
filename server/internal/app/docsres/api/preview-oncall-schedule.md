# Preview the on-call rotation over a window

`GET /api/v1/orgs/{org}/on-call-schedules/{uid}/preview`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | On-call schedule UID |
| `from` | query | string (date-time) | no | Window start (RFC3339). Defaults to now. |
| `days` | query | integer | no | Window length in days (1-365, default 14) |

## Responses

### 200

Preview slots

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of OncallPreviewSlot | no |  |
| `data[].userUid` | string (uuid) | yes |  |
| `data[].from` | string (date-time) | yes |  |
| `data[].to` | string (date-time) | yes |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
