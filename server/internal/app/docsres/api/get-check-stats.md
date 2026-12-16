# Aggregate check counters for an organization

`GET /api/v1/orgs/{org}/checks/stats`

Org-wide check counters computed server-side with a single SQL aggregation, so they are unaffected by the list endpoint's 100-row page clamp. Scope is the same set the list endpoint shows by default: non-deleted, non-internal checks. `total`, `byStatus`, `down` and `hardDown` span enabled and disabled checks alike; `enabled` and `disabled` partition the same set.

The counters are served from a per-organization in-memory cache with a 1-minute TTL, so they can lag a check create/delete or a status flip by up to that long. The availability fields are cached for 5 minutes. Clients needing an exact, immediately consistent count should read `pagination.total` from the list endpoint instead.

The availability fields fold the trailing 30 days of results and are the expensive part. `with` lets a client fetch the counters and the availability in separate requests and render each as it arrives. Without `with`, every field is returned. With `with`, only the fields of the listed parts are present.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `with` | query | string | no | Comma-separated parts to return: "counts" (`total`, `enabled`, `disabled`, `byStatus`, `down`, `hardDown`, `oldestEnabledCheckCreatedAt`) and "availability" (`availability24h`, `availability7d`, `availability30d`). Absent or empty: every part. Any other token is a 422 validation error. Example: `"counts"`. |

## Responses

### 200

Aggregate check counters. When `with` is set, only the fields of the listed parts are present.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `oldestEnabledCheckCreatedAt` | string (date-time), nullable | yes | Creation time of the oldest enabled check, null when there is none. Drives the one-time GitHub star prompt. |
| `total` | integer | yes | Every in-scope check — enabled plus disabled. Example: `262`. |
| `enabled` | integer | yes | Checks with enabled = true. Example: `250`. |
| `disabled` | integer | yes | Checks with enabled = false. Example: `12`. |
| `byStatus` | map of integer | yes | Count per check status. Every known status key (created, up, down, validating, degraded, warning, stale, unknown) is always present, with 0 when empty, so clients can index it without guards. Keys are the same tokens the list endpoint's `status` field carries. Example: `{"created":2,"up":240,"down":6,"validating":0,"degraded":2,"warning":0,"stale":0,"unknown":0}`. |
| `down` | integer | yes | Enabled checks the dashboard renders as failing (status down, error or timeout). Disabled checks keep their last status and are not counted. `error` and `timeout` are result-level statuses a check status never holds. Example: `6`. |
| `hardDown` | integer | yes | Enabled checks failing hard (status down or error), i.e. down excluding timeouts. Example: `6`. |
| `availability24h` | number, nullable | yes | 100 * successful / total over the trailing 24h window, combining `hour` rollup rows and `raw` result rows (successful = up + warning; lifecycle markers and reaped/abandoned raw rows are excluded from both sides). `null` when the window has no countable data (an empty or brand-new org) — never a fabricated 100. Example: `99.97`. |
| `availability7d` | number, nullable | yes | `availability24h` over the trailing 7 days, also counting `day` rollup rows that start inside the window. `null` when the window has no countable data. Example: `99.95`. |
| `availability30d` | number, nullable | yes | `availability24h` over the trailing 30 days, also counting `day` rollup rows that start inside the window. `null` when the window has no countable data. Example: `99.91`. |

### 404

Organization not found

Body: an `Error` object (`title`, `code`, `detail`).

### 422

Unknown `with` token

Body: an `Error` object (`title`, `code`, `detail`).
