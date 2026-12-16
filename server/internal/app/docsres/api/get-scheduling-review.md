# Scheduling review (dry run)

`GET /api/mgmt/scheduling/review`

Runs the daily scheduling review now, as a dry run: how crowded each region's per-second check load is, the checks the next review would move to spread it, and whether each region has too few or too many check runners. Nothing is written. Read-only and super-admin guarded.

## Authentication

`Authorization: Bearer <token>`.

## Responses

### 200

Scheduling review report

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | SchedulingReview | no | One scheduling review: the spread plan (moves, per-region load stats before and after) and the per-region sizing verdicts. |
| `data.at` | string (date-time) | no |  |
| `data.checks` | integer | no |  |
| `data.movableChecks` | integer | no |  |
| `data.applied` | integer | no |  |
| `data.rescheduled` | integer | no |  |
| `data.dryRun` | boolean | no |  |
| `data.spread` | object | no |  |
| `data.spread.moves` | array of object | no |  |
| `data.spread.moves[].checkUid` | string | no |  |
| `data.spread.moves[].from` | integer | no |  |
| `data.spread.moves[].to` | integer | no |  |
| `data.spread.moves[].delta` | integer | no |  |
| `data.spread.before` | map of SchedulingLoadStats | no |  |
| `data.spread.after` | map of SchedulingLoadStats | no |  |
| `data.spread.dropped` | boolean | no |  |
| `data.sizing` | array of SchedulingRegionSizing | no |  |
| `data.sizing[].region` | string | no | Job region; empty for region-less jobs. |
| `data.sizing[].workers` | integer | no |  |
| `data.sizing[].capacity` | integer | no |  |
| `data.sizing[].fastLaneReserved` | integer | no |  |
| `data.sizing[].avgBusy` | number | no |  |
| `data.sizing[].peakBusy` | number | no |  |
| `data.sizing[].slowPeakBusy` | number | no | Busiest second of the slow-lane checks alone, which may not use the fastLaneReserved runners. |
| `data.sizing[].delayP95Ms` | number | no |  |
| `data.sizing[].verdict` | string | no | One of: `add`, `remove`, `ok`, `unknown`. |
| `data.sizing[].recommendedCapacity` | integer | no |  |
| `data.sizing[].advice` | string | no |  |
| `data.sizing[].adviceCode` | string | no | The advice of a region as a code, for a client to word it. One of: `no_worker`, `pool_unreported`, `raise_pool`, `add_worker`, `remove_worker`, `lower_pool`, `ok`. |
| `data.sizing[].poolPerWorker` | integer | no | Pool each worker should get (adviceCode raise_pool or lower_pool). |
| `data.sizing[].capacityWithoutLargest` | integer | no | Runners left once the largest worker is gone (adviceCode remove_worker). |
| `data.sizing[].neededWithoutLargest` | integer | no | Runners still needed once the largest worker is gone (adviceCode remove_worker). |
| `data.sizing[].busiestSeconds` | array of object | no | The most loaded seconds of the hour, busiest first. |
| `data.sizing[].busiestSeconds[].second` | integer | no | Second of the hour, 0 to 3599. |
| `data.sizing[].busiestSeconds[].load` | number | no | Busy runners during that second. |
| `data.sizing[].minutePeaks` | array of number | no | The busiest second of each minute of the hour (60 values). |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
