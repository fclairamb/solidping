# Add member to organization

`POST /api/v1/orgs/{org}/members`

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
| `email` | string (email) | yes |  |
| `role` | string | yes | Member role, ordered `owner` > `admin` > `user` > `viewer` and hierarchical. `owner` may only be granted by a caller who is already an owner of the organization; anybody else gets 403 FORBIDDEN. `viewer` is read-only and enforced as such: every state-changing request is refused with 403 FORBIDDEN — a viewer reads everything and changes nothing, except their own notification settings and their own API tokens. Incident acknowledgement and resolution are writes. One of: `owner`, `admin`, `user`, `viewer`. |

## Responses

### 201

Member added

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

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 409

User is already a member

Body: an `Error` object (`title`, `code`, `detail`).
