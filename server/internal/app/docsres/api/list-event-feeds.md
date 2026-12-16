# List private event feeds

`GET /api/v1/orgs/{org}/event-feeds`

Org admin only. Lists the organization's private Atom feeds of incidents and events, without their secrets (a secret is only shown when the feed is created or rotated), plus the scope choices.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Responses

### 200

The feeds

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of EventFeed | yes |  |
| `data[].uid` | string (uuid) | yes |  |
| `data[].name` | string | yes |  |
| `data[].eventTypes` | array of string | yes | Exact event types and `family.*` items. |
| `data[].createdByUserUid` | string (uuid) | no |  |
| `data[].createdAt` | string (date-time) | yes |  |
| `data[].rotatedAt` | string (date-time) | no |  |
| `data[].lastUsedAt` | string (date-time) | no |  |
| `maxFeeds` | integer | yes |  |
| `scopeChoices` | array of string | yes |  |
| `defaultScope` | array of string | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
