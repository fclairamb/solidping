# List per-member paging coverage

`GET /api/v1/orgs/{org}/members/coverage`

Per-member notification coverage for the organization. Exposes channel TYPES and verified/enabled flags only — never a contact value, since per-user contacts belong to the member and are otherwise `users/me` scoped. `emailFallbackOnly` marks members nothing but email can reach. Admin only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Responses

### 200

Per-member coverage

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of MemberCoverage | yes |  |
| `data[].userUid` | string (uuid) | yes |  |
| `data[].email` | string | yes |  |
| `data[].name` | string | no |  |
| `data[].role` | string | yes |  |
| `data[].channels` | array of MemberChannelCoverage | yes |  |
| `data[].channels[].type` | string | yes | Contact channel type (email, phone, whatsapp, telegram, webpush, …) |
| `data[].channels[].verified` | boolean | yes |  |
| `data[].channels[].enabled` | boolean | yes |  |
| `data[].emailFallbackOnly` | boolean | yes | True when no enabled AND verified channel other than email exists — escalation can still reach this member, but only by email. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
