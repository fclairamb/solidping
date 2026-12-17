# List notification channels

`GET /api/v1/orgs/{org}/channels`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `type` | query | string | no | Filter by channel type (e.g., "slack", "webhook") |

## Responses

### 200

List of channels

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of Channel | no |  |
| `data[].uid` | string (uuid) | yes |  |
| `data[].type` | string | yes | Channel type (slack, discord, webhook, email, ...) |
| `data[].name` | string | yes |  |
| `data[].slug` | string | no | Optional per-organization-unique manifest key set by `sp apply`. |
| `data[].managedBy` | string | no | Name of the `sp apply` manifest that owns this channel. |
| `data[].enabled` | boolean | yes |  |
| `data[].isDefault` | boolean | yes |  |
| `data[].settings` | object | no | Public (non-secret) settings for the channel. |
| `data[].settingsPrivateKeys` | array of string | no | Names of settings stored encrypted (values omitted) |
| `data[].createdAt` | string (date-time) | yes |  |
| `data[].updatedAt` | string (date-time) | yes |  |
| `data[].lastDeliveryError` | object, nullable | no | Latest failed notification delivery through this channel, not followed by a later success. Omitted when the last delivery succeeded or none happened. |
| `data[].lastDeliveryError.at` | string (date-time) | yes |  |
| `data[].lastDeliveryError.eventType` | string | yes |  |
| `data[].lastDeliveryError.error` | string | yes |  |
| `data[].lastDeliveryError.httpStatusCode` | integer | no | HTTP status returned by the target, when there was one. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
