# Get one user of the global directory (super admin)

`GET /api/v1/system/users/{uid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `uid` | path | string (uuid) | yes | UID of the user |

## Responses

### 200

The user, with the organizations it belongs to

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string | yes |  |
| `email` | string | yes |  |
| `name` | string | yes |  |
| `avatarUrl` | string | yes |  |
| `superAdmin` | boolean | yes |  |
| `demo` | boolean | yes |  |
| `emailVerified` | boolean | yes |  |
| `totpEnabled` | boolean | yes |  |
| `mustChangePassword` | boolean | yes |  |
| `hasPassword` | boolean | yes | PasswordHash != nil — false means the account is SSO/OAuth-only. |
| `lastActiveAt` | string (date-time) | no |  |
| `createdAt` | string (date-time) | yes |  |
| `orgs` | array of AdminOrgMembership | yes |  |
| `orgs[].uid` | string | yes |  |
| `orgs[].slug` | string | yes |  |
| `orgs[].name` | string | yes |  |
| `orgs[].role` | string | yes | owner \| admin \| user \| viewer. |
| `orgs[].joinedAt` | string (date-time) | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
