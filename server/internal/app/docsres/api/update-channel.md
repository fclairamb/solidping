# Update a notification channel

`PATCH /api/v1/orgs/{org}/channels/{uid}`

Returns 400 when the update points a generic `webhook` channel at a
Discord, Slack or Teams webhook URL; the error names the native
integration type to use instead.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Channel (connection) UID |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `name` | string | no |  |
| `enabled` | boolean | no |  |
| `isDefault` | boolean | no |  |
| `settings` | object | no |  |

## Responses

### 200

Channel updated

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | yes |  |
| `type` | string | yes | Channel type (slack, discord, webhook, email, ...) |
| `name` | string | yes |  |
| `slug` | string | no | Optional per-organization-unique manifest key set by `sp apply`. |
| `managedBy` | string | no | Name of the `sp apply` manifest that owns this channel. |
| `enabled` | boolean | yes |  |
| `isDefault` | boolean | yes |  |
| `settings` | object | no | Public (non-secret) settings for the channel. |
| `settingsPrivateKeys` | array of string | no | Names of settings stored encrypted (values omitted) |
| `createdAt` | string (date-time) | yes |  |
| `updatedAt` | string (date-time) | yes |  |
| `lastDeliveryError` | object, nullable | no | Latest failed notification delivery through this channel, not followed by a later success. Omitted when the last delivery succeeded or none happened. |
| `lastDeliveryError.at` | string (date-time) | yes |  |
| `lastDeliveryError.eventType` | string | yes |  |
| `lastDeliveryError.error` | string | yes |  |
| `lastDeliveryError.httpStatusCode` | integer | no | HTTP status returned by the target, when there was one. |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
