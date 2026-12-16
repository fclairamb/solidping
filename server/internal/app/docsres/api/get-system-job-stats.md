# Job & check-schedule stats (all orgs)

`GET /api/v1/system/jobs/stats`

Aggregate job and check-schedule counts across every org (super-admin).

## Authentication

`Authorization: Bearer <token>`.

## Responses

### 200

Aggregate job stats

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | JobsStats | no |  |
| `data.jobs` | JobQueueStats | no | Background-jobs queue counts. |
| `data.jobs.pending` | integer | no |  |
| `data.jobs.running` | integer | no |  |
| `data.jobs.failed24h` | integer | no |  |
| `data.checks` | CheckScheduleStats | no | Check-schedule counts derived from lease state. |
| `data.checks.total` | integer | no |  |
| `data.checks.dueNow` | integer | no |  |
| `data.checks.inFlight` | integer | no |  |
| `data.checks.stalled` | integer | no |  |
| `data.checks.crashLooping` | integer | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
