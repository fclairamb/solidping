# Get a single result, with chronological neighbor UIDs

`GET /api/v1/orgs/{org}/checks/{check}/results/{uid}`

Returns one result row by UID. When the raw row has been rolled up into an aggregation (see retention/aggregation), falls back to the smallest-period aggregation covering the requested UID's embedded UUIDv7 timestamp and includes a `fallback` block describing the substitution. previousUid/nextUid identify the next-older/next-newer row in the same check + periodType series (the covering aggregation's series when a fallback applies), omitted at either boundary. Two rows sharing periodStart are ordered by uid, so stepping across them never skips or repeats.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `check` | path | string | yes | Check UID or slug |
| `uid` | path | string (uuid) | yes | Result UID |
| `region` | query | string | no | Narrows the previousUid/nextUid neighbor scope only (comma-separated for multiple); the requested row is still resolved by uid regardless of region. Omitted, neighbors are chronological across all regions. |

## Responses

### 200

The result, with optional fallback and neighbor UIDs

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | no |  |
| `checkUid` | string (uuid) | no |  |
| `periodType` | string | no |  |
| `periodStart` | string (date-time) | no |  |
| `periodEnd` | string (date-time) | no |  |
| `status` | string | no | Result status, mirroring every value `statusIntToString` can return: `up` and `warning` both count as available, `degraded` only appears on aggregated rollup rows, `down` covers every genuine failure (the raw `timeout` and `error` statuses are both reported as `down` here), `created` and `running` are attempts that have not been finalized, and `unknown` covers a missing or unrecognised raw status. `abandoned` marks an attempt nothing was ever reported for (see LastResult.status): terminal, excluded from availability, and never rendered as a failure. It is filterable on its own via `?status=abandoned`, and is deliberately NOT part of `?status=down`. One of: `up`, `warning`, `degraded`, `down`, `created`, `running`, `abandoned`, `unknown`. |
| `durationMs` | number | no | Duration in milliseconds (with=durationMs) |
| `durationMinMs` | number | no | Minimum duration in milliseconds (with=durationMinMs) |
| `durationMaxMs` | number | no | Maximum duration in milliseconds (with=durationMaxMs) |
| `durationAvgMs` | number | no | Average duration in milliseconds, from the stored aggregate (with=durationAvgMs). Populated on aggregated rollup rows (hour/day/month); absent on raw rows, which don't store it. |
| `durationP95Ms` | number | no | 95th-percentile duration in milliseconds, from the stored aggregate (with=durationP95Ms). Populated on aggregated rollup rows (hour/day/month); absent on raw rows, which don't store it. |
| `durationP50Ms` | number | no | Median (nearest-rank p50) duration in milliseconds, from the stored aggregate (with=durationP50Ms). Populated on aggregated rollup rows (hour/day/month) written after the column was added; absent on raw rows and on older rollups, which have no median. |
| `region` | string | no | Region identifier (with=region) |
| `checkSlug` | string | no | Check slug (with=checkSlug) |
| `checkName` | string | no | Check name (with=checkName) |
| `metrics` | object | no | Performance metrics (with=metrics). HTTP checks record the phase timings in milliseconds, each present only when that phase ran: dns_time_ms, connect_time_ms, tls_time_ms, ttfb_time_ms, download_time_ms (only when the body was read) and redirect_time_ms (only after a redirect). Phases describe the final hop of a redirect chain. Checks with `reuseConnections` also record connection_reused (1 when the probe rode a connection an earlier probe opened, so connect_time_ms and tls_time_ms are absent, 0 otherwise). |
| `output` | object | no | Diagnostic output (with=output). Free-form and check-type specific. For passive checks (heartbeat, email), rows written by the scheduler rather than by an inbound signal carry `evaluation: true` plus `lastSignalAt` / `lastSignalResultUid`; see the "Two kinds of result rows" section of the Heartbeat documentation (/docs/features/check-types#heartbeat). |
| `availabilityPct` | number | no | Availability percentage for aggregated periods, derived from successfulChecks / totalChecks × 100 (with=availabilityPct). |
| `archived` | boolean | no | Rollup rows only (hour, day, month), a base field omitted when unknown. `true`: detail of this bucket was archived, so a raw list of its window can be read back; `false`: the bucket was compacted with archiving off. Absent on raw rows and on rows compacted before the field existed. A hint: a `true` row whose file was deleted simply has no detail. |
| `fallback` | ResultFallbackInfo | no | Present when the requested raw result UID had already been rolled up into an aggregation; describes the substitution. |
| `fallback.requestedUid` | string (uuid) | no | The originally requested (now-deleted) raw result UID. |
| `fallback.requestedAt` | string (date-time) | no | Timestamp embedded in the requested UUIDv7 UID. |
| `fallback.reason` | string | no | One of: `rolled_up_to_hour`, `rolled_up_to_day`, `rolled_up_to_month`. |
| `previousUid` | string (uuid) | no | Next-older result in the same check + periodType series (optionally narrowed by ?region=). Omitted when this is the oldest result in scope. |
| `nextUid` | string (uuid) | no | Next-newer result in the same series. Omitted when this is the newest result in scope. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
