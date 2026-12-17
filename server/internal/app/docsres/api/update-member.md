# Update member role

`PATCH /api/v1/orgs/{org}/members/{uid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Member UID |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `role` | string | no | New member role. Demoting a member to `viewer` takes effect on their very next request — the role is read from the membership row, not from the token they are holding, so existing sessions and personal access tokens stop writing immediately. Granting `owner`, or changing the role of a member who currently IS an owner, requires the caller to be an owner (403 FORBIDDEN otherwise). The organization's last owner can never be demoted (409 CONFLICT) — transfer ownership by promoting a second owner first, then demoting yourself. One of: `owner`, `admin`, `user`, `viewer`. |

## Responses

### 200

Member updated

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | no |  |
| `userUid` | string (uuid) | no |  |
| `email` | string (email) | no |  |
| `name` | string | no |  |
| `avatarUrl` | string | no |  |
| `role` | string | no | Member role, ordered `owner` > `admin` > `user` > `viewer` and hierarchical. `viewer` is read-only: it reads everything and changes nothing, except its own notification settings and its own API tokens. One of: `owner`, `admin`, `user`, `viewer`. |
| `joinedAt` | string (date-time) | no |  |
| `createdAt` | string (date-time) | no |  |
| `lastSessionActivityAt` | string (date-time), nullable | no | When the member was last in the dashboard: the later of their most recent refresh-token (session) activity — soft-deleted sessions included, since logging out or being revoked doesn't erase that the session was live — and their last login. Bumped at most hourly while a session is active. `null` if the member has never signed in. |
| `lastTokenActivityAt` | string (date-time), nullable | no | When one of the member's credentials (a personal access token, or an OAuth refresh grant used by an MCP/CLI client) was last used, independent of dashboard presence — evidence an automation, not necessarily the person, is still active. Soft-deleted rows count; a personal access token that was minted but never used does not. `null` if the member owns no such credential activity. |

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 409

Cannot demote last admin

Body: an `Error` object (`title`, `code`, `detail`).
