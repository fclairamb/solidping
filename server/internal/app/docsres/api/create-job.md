# Create a job (org admin, allowlisted types only)

`POST /api/v1/orgs/{org}/jobs`

Enqueues a background job. **Requires org admin** — a member with the
`user` or `viewer` role is refused with 403.

Only allowlisted job types may be created through this endpoint, and
the allowlist currently contains **`sleep`** alone. Every other type
(`email`, `webhook`, `aggregation`, `notification`, the discovery
family, …) is refused with 403: they are internal plumbing enqueued by
SolidPing itself, and exposing them would hand any caller an arbitrary
mail sender (`email`) and arbitrary server-side HTTP requests
(`webhook`).

An unknown job type, or a `config` that is invalid for the requested
type, is a 400 — never a 500.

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
| `type` | string | yes | Job type. Only allowlisted types may be created through the public endpoint — currently `sleep` only. Anything else is refused with 403. |
| `config` | object | no |  |

## Responses

### 201

Job created

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | Job | no |  |
| `data.uid` | string (uuid) | no |  |
| `data.organizationUid` | string (uuid) | no |  |
| `data.type` | string | no |  |
| `data.config` | object | no |  |
| `data.status` | string | no | One of: `pending`, `running`, `completed`, `failed`, `cancelled`. |
| `data.createdAt` | string (date-time) | no |  |
| `data.startedAt` | string (date-time) | no |  |
| `data.completedAt` | string (date-time) | no |  |
| `data.result` | object | no |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Caller is not an org admin, or the job type is not on the
public-creation allowlist.

Body: an `Error` object (`title`, `code`, `detail`).
