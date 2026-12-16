# Rotate a private event feed's secret

`POST /api/v1/orgs/{org}/event-feeds/{uid}/rotate`

Org admin only. Replaces the secret: the previous URL answers 410 Gone from now on. Returns the new secret and URL, once.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Event feed UID |

## Responses

### 200

Secret rotated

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

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
