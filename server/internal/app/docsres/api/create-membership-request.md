# Request to join an organization

`POST /api/v1/auth/membership-requests`

## Authentication

`Authorization: Bearer <token>`.

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `orgSlug` | string | yes | Slug of the organization to join. |
| `message` | string | no | Optional message to the org admins. |

## Responses

### 201

Membership request created

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | yes |  |
| `organization` | OrganizationRef | yes |  |
| `organization.uid` | string (uuid) | yes |  |
| `organization.slug` | string | yes |  |
| `organization.name` | string | yes |  |
| `status` | string | yes | One of: `pending`, `approved`, `rejected`, `canceled`. |
| `message` | string | no |  |
| `decisionReason` | string | no |  |
| `createdAt` | string (date-time) | yes |  |
| `decidedAt` | string (date-time) | no |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 409

Resource conflict

Body: an `Error` object (`title`, `code`, `detail`).
