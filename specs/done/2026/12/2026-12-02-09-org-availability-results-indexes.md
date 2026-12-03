---
model: sonnet
effort: medium
---

# The org availability KPI scans the whole `results` table on PostgreSQL

GitHub Issue: https://github.com/fclairamb/solidping-business/issues/140

## Source

In-app report on v0.62.0: the dashboard home (`/d/orgs/<org>`) is slow, `GET /api/v1/orgs/<org>/checks/stats` took about 3 s. The reporter suggested a staged load through `?with=`. That part is done (see below); this spec is the remaining root cause.

## Problem

Measured on the dev database (PostgreSQL 19, org `3c9d374e`, 512 checks, ~900k of the table's ~1.1M `results` rows), `EXPLAIN (ANALYZE, BUFFERS)` of the queries behind `/checks/stats`:

- `GetCheckStatusCounts` (`server/internal/db/postgres/postgres.go`, GROUP BY on `checks`): 28 ms.
- `GetOrgAvailability`, rollup tier (`period_type != 'raw'`, `period_start` in the last 30 days): **Parallel Seq Scan on results**, 2.7 s, 62k buffers read from disk.
- `GetOrgAvailability`, raw tier (`period_type = 'raw'`): **Parallel Seq Scan on results**, 4.4 s, 62k buffers read again.

Neither partial index fits an org-wide time range: `results_raw_idx (organization_uid, check_uid, period_start desc) WHERE period_type = 'raw'` and `results_aggregated_idx (organization_uid, check_uid, period_type, period_start desc) WHERE period_type != 'raw'` both put `check_uid` before the time column, and the raw tier also needs `status` from the heap. So the planner reads the whole table, twice.

Already shipped for the same issue (commit `fix(dashboard): load the check stats in stages`):

- `GET /checks/stats?with=counts|availability`. The dashboard renders the counters first and fills in the availability tile when it lands.
- The availability part has its own cache (5 min, was 1 min with the counters), with concurrent misses of one org sharing one computation.
- The two tier queries run concurrently, so a cold miss waits for the slower one, not the sum.

A cold availability miss still costs seconds on a large org, every 5 minutes.

## Why a spec

A DB migration (new indexes on `results`, the hottest insert table).

## Proposal

1. New PostgreSQL migration (next `NNN`, see `wiki/conventions/migrations.md`), using `CREATE INDEX CONCURRENTLY` outside a transaction, as the existing non-transactional migrations do:
   - `results_raw_org_period_idx ON results (organization_uid, period_start) INCLUDE (status) WHERE period_type = 'raw'`
   - `results_aggregated_org_period_idx ON results (organization_uid, period_start) INCLUDE (successful_checks, total_checks) WHERE period_type != 'raw'`
   Measure the write cost first: `results` takes every check run. If one index costs too much on insert, keep the rollup one (rollup rows are written by the aggregation job only) and measure the raw tier alone.
2. Same indexes for SQLite if `GetOrgAvailability` in `server/internal/db/sqlite/sqlite.go` shows the same full scan (`EXPLAIN QUERY PLAN`).
3. A plan test in the style of `server/internal/db/postgres/uptimebar_plan_postgres_test.go`: seed several orgs, `ANALYZE`, assert the two `GetOrgAvailability` queries do not contain `Seq Scan on results`.
4. Record the before/after timings of the dev org in the PR.

## Measurements

SQLite (step 2, `EXPLAIN QUERY PLAN` on a seeded in-memory DB, both tier queries of `GetOrgAvailability`): `SEARCH results USING INDEX results_aggregated_unique_idx (organization_uid=?)` and `SEARCH results USING INDEX results_raw_idx (organization_uid=?)`. Both are indexed searches on the org prefix, not a full scan, so no SQLite index was added (a new org+time index there stole the plan of the chart and recent-results queries).

PostgreSQL 17 side-car (step 4), 4.5M `results` rows (5 orgs x 100 checks, 8000 raw + 720 hourly + 365 daily rows each), target org = 20 % of the table, 30-day window, `VACUUM ANALYZE`:

| Query | Before (existing indexes) | After (migration 048) |
|---|---|---|
| rollup tier | bitmap heap scan on `results_aggregated_idx`, 24.9 ms, 6.2k buffers | parallel index-only scan on `results_aggregated_org_period_idx`, 10.4 ms, 0.5k buffers |
| raw tier | bitmap heap scan on `results_raw_idx`, 263 ms, 63k buffers | parallel index-only scan on `results_raw_org_period_idx`, 89 ms, 4.8k buffers |

On the dev database (one org holding ~80 % of the table) the planner chose a seq scan (2.7 s + 4.4 s); the side-car shows the I/O reduction (13x fewer buffers on the raw tier) that the index-only scan brings.

## Closing the issue

The issue fclairamb/solidping-business#140 is closed by the staged-loading commit. This spec only references it: when archived, nothing more to close.
