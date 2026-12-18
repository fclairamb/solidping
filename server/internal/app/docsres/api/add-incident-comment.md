# Add a comment to an incident

`POST /api/v1/orgs/{org}/incidents/{uid}/comments`

Appends a free-text comment to the incident's timeline as an append-only `incident.comment` event authored by the calling user (`source: "web"`). Comments are read back through the incident events endpoint. Slack thread replies produce the same event type with `source: "slack"`. Append-only — no edit or delete.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Incident UID |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `text` | string | yes | Comment body, plain text, non-empty after trimming. |

## Responses

### 201

Comment created

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | no |  |
| `incidentUid` | string (uuid) | no |  |
| `checkUid` | string (uuid) | no |  |
| `eventType` | string | no | Event type. Deliberately NOT an enum: the catalogue grows with the product (see wiki/api-specification/events-catalogue.md), and a client that hard-fails on an unknown value would break on every new family. |
| `actorType` | string | no | One of: `system`, `user`, `api_token`, `service`. |
| `actorUid` | string (uuid) | no | Acting user. This is the audit trail's `actor_user_uid` — filter on it with the `actorUserUid` query parameter. |
| `actorName` | string | no | Acting user's display name, resolved for the returned page. |
| `actorEmail` | string (email) | no | Acting user's email, resolved for the returned page. |
| `sourceIp` | string | no | Client address the action came from. Returned to org admins and owners only, and absent entirely when `audit.capture_ip` is off. |
| `userAgent` | string | no | User-Agent of the originating request, truncated. Admin/owner only. |
| `payload` | object | no |  |
| `targetUserName` | string | no | On an `auth.login_failed` row, the display name of the org member whose account was tried. Admin/owner only; absent when the typed email (`payload.email`) matches no member. Non-admin members only receive the `auth.login_failed` rows against their own account. On a `member.*` row, the display name of the member the event is about (`payload.target_uid`), for every reader; absent when that user has no name or no longer exists. |
| `createdAt` | string (date-time) | no |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
