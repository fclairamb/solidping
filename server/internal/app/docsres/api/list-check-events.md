# List events for a check

`GET /api/v1/orgs/{org}/checks/{checkUid}/events`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `checkUid` | path | string | yes | Check UID (UUID) or slug |
| `cursor` | query | string | no | Opaque keyset cursor; pass the previous response's `pagination.cursor` back verbatim. A cursor that cannot be parsed starts from the first page. With `order=asc` it means "strictly after this row" and the response always carries a cursor for its last row, even on the last page (an empty page returns the cursor it was given), so a consumer stores it and resumes from it later. |
| `order` | query | string | no | Sort order on `(created_at, uid)`. `desc` (default) is newest first. `asc` is oldest first and only returns events older than 5 seconds (settle window), so a consumer sees a row at most 5 s late and never skips one. One of: `desc`, `asc`. Default: `"desc"`. |
| `size` | query | integer | no | Results per page (default 20, max 100) Default: `20`. |

## Responses

### 200

List of events

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of Event | no |  |
| `data[].uid` | string (uuid) | no |  |
| `data[].incidentUid` | string (uuid) | no |  |
| `data[].checkUid` | string (uuid) | no |  |
| `data[].eventType` | string | no | Event type. Deliberately NOT an enum: the catalogue grows with the product (see wiki/api-specification/events-catalogue.md), and a client that hard-fails on an unknown value would break on every new family. |
| `data[].actorType` | string | no | One of: `system`, `user`, `api_token`, `service`. |
| `data[].actorUid` | string (uuid) | no | Acting user. This is the audit trail's `actor_user_uid` — filter on it with the `actorUserUid` query parameter. |
| `data[].actorName` | string | no | Acting user's display name, resolved for the returned page. |
| `data[].actorEmail` | string (email) | no | Acting user's email, resolved for the returned page. |
| `data[].sourceIp` | string | no | Client address the action came from. Returned to org admins and owners only, and absent entirely when `audit.capture_ip` is off. |
| `data[].userAgent` | string | no | User-Agent of the originating request, truncated. Admin/owner only. |
| `data[].payload` | object | no |  |
| `data[].targetUserName` | string | no | On an `auth.login_failed` row, the display name of the org member whose account was tried. Admin/owner only; absent when the typed email (`payload.email`) matches no member. Non-admin members only receive the `auth.login_failed` rows against their own account. On a `member.*` row, the display name of the member the event is about (`payload.target_uid`), for every reader; absent when that user has no name or no longer exists. |
| `data[].createdAt` | string (date-time) | no |  |
| `pagination` | CursorPagination | no |  |
| `pagination.total` | integer | no |  |
| `pagination.cursor` | string | no | Cursor for next page (empty if no more results) |
| `pagination.size` | integer | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
