# Per-worker check-lane load statistics

`GET /api/v1/system/scheduling/lane-load`

Computes, server-side, each worker's offered check load per scheduling lane (fast / slow): eligible job counts, summed cost and delay EWMAs, and the summed duty cycle (100 × cost EWMA / period, i.e. how many runner slots the lane's steady-state demand occupies). "Offered" means every enabled job the worker is eligible to claim — jobs without a region count for every worker, region-scoped jobs count for workers whose region has the job's region as a prefix — so workers sharing a region report the same load. Super-admin only.

## Authentication

`Authorization: Bearer <token>`.

## Responses

### 200

Per-worker lane load report

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of WorkerLaneLoad | yes |  |
| `data[].workerUid` | string | yes |  |
| `data[].name` | string | yes |  |
| `data[].region` | string | no |  |
| `data[].lastActiveAt` | string (date-time) | no |  |
| `data[].fast` | LaneLoadStats | yes | One lane's offered load for a worker. |
| `data[].fast.jobs` | integer | yes | Enabled check jobs in this lane the worker is eligible to claim. |
| `data[].fast.costEwmaSumMs` | number | yes | Sum of the jobs' cost EWMAs (ms) — wall-clock cost of one full pass. |
| `data[].fast.delayEwmaSumMs` | number | yes | Sum of the jobs' start-lateness EWMAs (ms) — grows when the lane runs behind. |
| `data[].fast.dutySumPct` | number | yes | Sum of per-job duty cycles (100 × cost EWMA / period). 100 ≈ one permanently occupied runner slot; compare against the worker's pool capacity to judge overload. |
| `data[].slow` | LaneLoadStats | yes | One lane's offered load for a worker. |
| `data[].slow.jobs` | integer | yes | Enabled check jobs in this lane the worker is eligible to claim. |
| `data[].slow.costEwmaSumMs` | number | yes | Sum of the jobs' cost EWMAs (ms) — wall-clock cost of one full pass. |
| `data[].slow.delayEwmaSumMs` | number | yes | Sum of the jobs' start-lateness EWMAs (ms) — grows when the lane runs behind. |
| `data[].slow.dutySumPct` | number | yes | Sum of per-job duty cycles (100 × cost EWMA / period). 100 ≈ one permanently occupied runner slot; compare against the worker's pool capacity to judge overload. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
