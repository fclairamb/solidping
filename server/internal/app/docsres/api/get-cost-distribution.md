# Scheduler cost/delay distribution

`GET /api/mgmt/scheduling/cost-distribution`

Returns an aggregate, low-cardinality distribution of the scheduler's per-job cost_ewma_ms and delay_ewma_ms across all check_jobs, plus fast/slow job counts at a candidate threshold. Read-only and super-admin guarded. Used to decide whether fast/slow scheduling lanes are warranted.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `thresholdMs` | query | integer | no | Candidate fast/slow boundary in milliseconds (default 1000). |

## Responses

### 200

Cost/delay distribution

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | CostDistribution | no |  |
| `data.totalJobs` | integer | no | Number of check_jobs rows considered. |
| `data.thresholdMs` | integer | no | Candidate fast/slow boundary used for the counts (ms). |
| `data.fastJobs` | integer | no | Count with cost_ewma_ms <= thresholdMs. |
| `data.slowJobs` | integer | no | Count with cost_ewma_ms > thresholdMs. |
| `data.costEwmaMs` | object | no | Distribution of cost_ewma_ms — per-job EWMA of execution duration (ms), timeouts pinned to the execution ceiling. This is the only signal that steers claim ordering (deprioritization offset = cost × 2, clamped to 60s). |
| `data.costEwmaMs.p50` | number (double) | no |  |
| `data.costEwmaMs.p90` | number (double) | no |  |
| `data.costEwmaMs.p99` | number (double) | no |  |
| `data.costEwmaMs.max` | number (double) | no |  |
| `data.delayEwmaMs` | object | no | Distribution of delay_ewma_ms — per-job EWMA of probe start lateness versus the user-configured scheduled_at (probe start − scheduled_at, floored at 0, in ms). Pure telemetry: it measures head-of-line blocking under contention but does not steer claim ordering (the deprioritization offset is cost-only). A probe that starts on time contributes 0. |
| `data.delayEwmaMs.p50` | number (double) | no |  |
| `data.delayEwmaMs.p90` | number (double) | no |  |
| `data.delayEwmaMs.p99` | number (double) | no |  |
| `data.delayEwmaMs.max` | number (double) | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
