# List the caller's own membership requests

`GET /api/v1/auth/membership-requests`

## Authentication

`Authorization: Bearer <token>`.

## Responses

### 200

The caller's membership requests

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of MembershipRequestSummary | no |  |
| `data[].uid` | string (uuid) | yes |  |
| `data[].organization` | OrganizationRef | yes |  |
| `data[].organization.uid` | string (uuid) | yes |  |
| `data[].organization.slug` | string | yes |  |
| `data[].organization.name` | string | yes |  |
| `data[].status` | string | yes | One of: `pending`, `approved`, `rejected`, `canceled`. |
| `data[].message` | string | no |  |
| `data[].decisionReason` | string | no |  |
| `data[].createdAt` | string (date-time) | yes |  |
| `data[].decidedAt` | string (date-time) | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).
