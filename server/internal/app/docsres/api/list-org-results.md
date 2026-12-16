# List results across all checks in organization

`GET /api/v1/orgs/{org}/results`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `checkUid` | query | string | no | Filter by check UID or slug (comma-separated for multiple). At most 100 entries, empty and repeated ones included; more is a 400 VALIDATION_ERROR. Repeated identifiers are looked up once. |
| `checkType` | query | string | no | Filter by check type (comma-separated for multiple) |
| `status` | query | string | no | Filter by status (comma-separated for multiple) |
| `region` | query | string | no | Filter by region (comma-separated for multiple) |
| `periodType` | query | string | no | Filter by period type (comma-separated for multiple). Both useful indexes on `results` are partial and split on `period_type = 'raw'`, so a single request naming raw AND a rollup tier is served by neither and sequentially scans the table — ask for one side per request. A raw-only request is additionally clamped server-side to the raw-retention band (see the `window` object on the response); rows older than that were deleted by the aggregation job. When the result archive is enabled and exactly one check is requested, a raw request whose `periodStartAfter` is older than the band is served from the archive instead of being clamped (`window.source` is `archive`). It is limited to a 31 day span (400 `VALIDATION_ERROR`) and 10,000 results (400 `TOO_MANY_RESULTS`), counted from the rollup rows of the window. |
| `periodStartAfter` | query | string (date-time) | no | RFC3339 timestamp. Filters on `period_start >= value`. For a raw-only request the server may move this forward to the raw-retention boundary; the effective value is echoed in the response's `window` object. |
| `periodEndBefore` | query | string (date-time) | no | RFC3339 timestamp. Despite the name it filters on `period_start < value`, NOT on `period_end` — an aggregated bucket that starts inside the window and ends outside it IS returned. That is deliberate and charting depends on it: a partially visible bucket should still be drawn. |
| `cursor` | query | string | no | Cursor for pagination |
| `limit` | query | integer | no | Results per page (default 100, max 1000) Default: `100`. |
| `size` | query | integer | no | Deprecated alias for `limit`. |
| `with` | query | string | no | Comma-separated optional fields to include. durationAvgMs and durationP95Ms and durationP50Ms are populated on aggregated rollup rows (hour/day/month) from the stored duration_avg/duration_p95/ duration_p50 columns; all are absent on raw rows, which don't store them. durationP50Ms is also absent on rollups that predate the column. |

## Responses

### 200

List of results

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of OrgResult | no |  |
| `data[].uid` | string (uuid) | no |  |
| `data[].checkUid` | string (uuid) | no |  |
| `data[].periodType` | string | no |  |
| `data[].periodStart` | string (date-time) | no |  |
| `data[].periodEnd` | string (date-time) | no |  |
| `data[].status` | string | no | Result status, mirroring every value `statusIntToString` can return: `up` and `warning` both count as available, `degraded` only appears on aggregated rollup rows, `down` covers every genuine failure (the raw `timeout` and `error` statuses are both reported as `down` here), `created` and `running` are attempts that have not been finalized, and `unknown` covers a missing or unrecognised raw status. `abandoned` marks an attempt nothing was ever reported for (see LastResult.status): terminal, excluded from availability, and never rendered as a failure. It is filterable on its own via `?status=abandoned`, and is deliberately NOT part of `?status=down`. One of: `up`, `warning`, `degraded`, `down`, `created`, `running`, `abandoned`, `unknown`. |
| `data[].durationMs` | number | no | Duration in milliseconds (with=durationMs) |
| `data[].durationMinMs` | number | no | Minimum duration in milliseconds (with=durationMinMs) |
| `data[].durationMaxMs` | number | no | Maximum duration in milliseconds (with=durationMaxMs) |
| `data[].durationAvgMs` | number | no | Average duration in milliseconds, from the stored aggregate (with=durationAvgMs). Populated on aggregated rollup rows (hour/day/month); absent on raw rows, which don't store it. |
| `data[].durationP95Ms` | number | no | 95th-percentile duration in milliseconds, from the stored aggregate (with=durationP95Ms). Populated on aggregated rollup rows (hour/day/month); absent on raw rows, which don't store it. |
| `data[].durationP50Ms` | number | no | Median (nearest-rank p50) duration in milliseconds, from the stored aggregate (with=durationP50Ms). Populated on aggregated rollup rows (hour/day/month) written after the column was added; absent on raw rows and on older rollups, which have no median. |
| `data[].region` | string | no | Region identifier (with=region) |
| `data[].checkSlug` | string | no | Check slug (with=checkSlug) |
| `data[].checkName` | string | no | Check name (with=checkName) |
| `data[].metrics` | object | no | Performance metrics (with=metrics). HTTP checks record the phase timings in milliseconds, each present only when that phase ran: dns_time_ms, connect_time_ms, tls_time_ms, ttfb_time_ms, download_time_ms (only when the body was read) and redirect_time_ms (only after a redirect). Phases describe the final hop of a redirect chain. Checks with `reuseConnections` also record connection_reused (1 when the probe rode a connection an earlier probe opened, so connect_time_ms and tls_time_ms are absent, 0 otherwise). |
| `data[].output` | object | no | Diagnostic output (with=output). Free-form and check-type specific. For passive checks (heartbeat, email), rows written by the scheduler rather than by an inbound signal carry `evaluation: true` plus `lastSignalAt` / `lastSignalResultUid`; see the "Two kinds of result rows" section of the Heartbeat documentation (/docs/features/check-types#heartbeat). |
| `data[].availabilityPct` | number | no | Availability percentage for aggregated periods, derived from successfulChecks / totalChecks × 100 (with=availabilityPct). |
| `data[].archived` | boolean | no | Rollup rows only (hour, day, month), a base field omitted when unknown. `true`: detail of this bucket was archived, so a raw list of its window can be read back; `false`: the bucket was compacted with archiving off. Absent on raw rows and on rows compacted before the field existed. A hint: a `true` row whose file was deleted simply has no detail. |
| `pagination` | ResultsCursorPagination | no | Cursor pagination for the results endpoint only — deliberately no `total`. `results` is the largest table in the system, and an unbounded COUNT(*) on every page load is too expensive to compute (see the Results section of the API wiki). Page forward with `cursor` until it comes back empty. |
| `pagination.cursor` | string | no | Cursor for next page (empty if no more results) |
| `pagination.size` | integer | no |  |
| `window` | ResultsWindow | no | The time window the server actually queried. A raw-only request is clamped to the raw-retention band, so this is not always the window that was asked for. Always present — `clamped: false` is an answer, letting a client tell a clamp from a genuinely empty range and size a follow-up request. Additive and optional to read. |
| `window.periodStartAfter` | string (date-time) | no | Effective `period_start >=` bound; absent when unbounded. |
| `window.periodEndBefore` | string (date-time) | no | Effective `period_start <` bound (not `period_end` — see the query parameter description); absent when unbounded. |
| `window.clamped` | boolean | no | True when the server moved `periodStartAfter` forward from the requested value. |
| `window.source` | string | no | `archive` when the rows were read from the result archive (a raw request on a window older than the raw-retention band). Absent when the rows come from the database. One of: `archive`. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
