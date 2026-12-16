# List organization members

`GET /api/v1/orgs/{org}/members`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Responses

### 200

List of members

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of Member | no |  |
| `data[].uid` | string (uuid) | no |  |
| `data[].userUid` | string (uuid) | no |  |
| `data[].email` | string (email) | no |  |
| `data[].name` | string | no |  |
| `data[].avatarUrl` | string | no |  |
| `data[].role` | string | no | Member role, ordered `owner` > `admin` > `user` > `viewer` and hierarchical. `viewer` is read-only: it reads everything and changes nothing, except its own notification settings and its own API tokens. One of: `owner`, `admin`, `user`, `viewer`. |
| `data[].joinedAt` | string (date-time) | no |  |
| `data[].createdAt` | string (date-time) | no |  |
| `data[].lastSessionActivityAt` | string (date-time), nullable | no | When the member was last in the dashboard: the later of their most recent refresh-token (session) activity — soft-deleted sessions included, since logging out or being revoked doesn't erase that the session was live — and their last login. Bumped at most hourly while a session is active. `null` if the member has never signed in. |
| `data[].lastTokenActivityAt` | string (date-time), nullable | no | When one of the member's credentials (a personal access token, or an OAuth refresh grant used by an MCP/CLI client) was last used, independent of dashboard presence — evidence an automation, not necessarily the person, is still active. Soft-deleted rows count; a personal access token that was minted but never used does not. `null` if the member owns no such credential activity. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
