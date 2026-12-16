# List an organization's membership requests

`GET /api/v1/orgs/{org}/membership-requests`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `status` | query | string | no | Filter by status (pending, approved, rejected, canceled) One of: `pending`, `approved`, `rejected`, `canceled`. |

## Responses

### 200

Membership requests for the organization

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of MembershipRequestAdminView | no |  |
| `data[].uid` | string (uuid) | yes |  |
| `data[].user` | MembershipRequestUser | yes |  |
| `data[].user.uid` | string (uuid) | yes |  |
| `data[].user.email` | string (email) | yes |  |
| `data[].user.name` | string | no |  |
| `data[].user.avatarUrl` | string | no |  |
| `data[].user.role` | string | no |  |
| `data[].status` | string | yes | One of: `pending`, `approved`, `rejected`, `canceled`. |
| `data[].message` | string | no |  |
| `data[].decisionReason` | string | no |  |
| `data[].createdAt` | string (date-time) | yes |  |
| `data[].decidedAt` | string (date-time) | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
