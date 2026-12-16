# Search and page the global user directory (super admin)

`GET /api/v1/system/users`

One row per user account, with the organizations it belongs to
attached. Read-only. The response is an explicit allow-list — it
never carries passwordHash, totpSecret or totpRecoveryCodes.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `q` | query | string | no | Case-insensitive substring match on email or name. A literal `%` or `_` is matched literally, never as a wildcard. |
| `limit` | query | integer | no | Page size (1-200, default 50) |
| `offset` | query | integer | no |  |

## Responses

### 200

Users matching the search

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of AdminUserRow | yes |  |
| `data[].uid` | string | yes |  |
| `data[].email` | string | yes |  |
| `data[].name` | string | yes |  |
| `data[].avatarUrl` | string | yes |  |
| `data[].superAdmin` | boolean | yes |  |
| `data[].demo` | boolean | yes |  |
| `data[].emailVerified` | boolean | yes |  |
| `data[].totpEnabled` | boolean | yes |  |
| `data[].mustChangePassword` | boolean | yes |  |
| `data[].hasPassword` | boolean | yes | PasswordHash != nil — false means the account is SSO/OAuth-only. |
| `data[].lastActiveAt` | string (date-time) | no |  |
| `data[].createdAt` | string (date-time) | yes |  |
| `data[].orgs` | array of AdminOrgMembership | yes |  |
| `data[].orgs[].uid` | string | yes |  |
| `data[].orgs[].slug` | string | yes |  |
| `data[].orgs[].name` | string | yes |  |
| `data[].orgs[].role` | string | yes | owner \| admin \| user \| viewer. |
| `data[].orgs[].joinedAt` | string (date-time) | no |  |
| `total` | integer | yes | Users matching the search, before paging. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
