# Create a private event feed

`POST /api/v1/orgs/{org}/event-feeds`

Org admin only. Mints a named feed and returns its secret and URL, once. `eventTypes` defaults to `incident.*`, `check.created`, `check.updated` and `check.deleted`; it may also carry `status_update.*` and `maintenance_window.*`. At most 10 feeds per organization. Audited as `org.settings_updated`.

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
| `name` | string | yes |  |
| `eventTypes` | array of string | no |  |

## Responses

### 201

Feed created; the secret is not shown again

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | yes |  |
| `name` | string | yes |  |
| `eventTypes` | array of string | yes | Exact event types and `family.*` items. |
| `createdByUserUid` | string (uuid) | no |  |
| `createdAt` | string (date-time) | yes |  |
| `rotatedAt` | string (date-time) | no |  |
| `lastUsedAt` | string (date-time) | no |  |
| `secret` | string | yes | Shown once. |
| `path` | string | yes |  |
| `url` | string | yes |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 409

Resource conflict

Body: an `Error` object (`title`, `code`, `detail`).
