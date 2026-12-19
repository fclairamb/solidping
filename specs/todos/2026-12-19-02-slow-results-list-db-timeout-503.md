---
model: sonnet
effort: medium
---

# A slow results list query crosses the driver read timeout and surfaces as a generic 500

GitHub Issue: https://github.com/fclairamb/solidping-business/issues/190

## Source

A daily review of the pod logs (private tracker) listed five small findings. Four of them
are fixed directly on the branch that carries this spec (escalation step gone logged at
ERROR, unsubscribe replay logging a failed INSERT, pgdriver lines outside the JSON log
stream, JMAP inbox found only by name). This spec covers the fifth, and the follow-up
comment that showed it now reaches users:

- On a dev instance, `slow SQL query` WARN lines rose about 4x in a day. Grouped by
  statement: the results list `SELECT "result"."uid", …` dominated (~580), then the
  `date_bin(...)` per-check buckets, the `SUM(CASE WHEN period_start >= ? AND status …)`
  aggregate, `CountResultsByPeriodType` (table-wide, 0.5-1.5 s) and `MAX(period_start)` per
  region. Production stayed flat, which points at the dev `results` table having grown or
  compaction lagging there.
- Two requests to `GET /api/v1/orgs/{org}/results` then failed with
  `read tcp …:5432: i/o timeout` and answered HTTP 500 (`results/handler.go` `ListResults` →
  `handleListError` → `base.WriteInternalError`), also captured as an exception by error
  tracking. The dashboard showed an error instead of results.

The report is right on both counts; nothing was reproduced against the dev database from
here (read access to it is needed for the EXPLAIN).

## Problem

1. **No read timeout policy on the production pool.** `server/internal/db/postgres/postgres.go`
   (`New`, the `sql.OpenDB(pgdriver.NewConnector(pgdriver.WithDSN(…)))` line) sets only the
   DSN, so pgdriver's default 10 s socket read timeout applies. `NewEmbedded` already raises
   it for tests (`embeddedReadTimeout`). A query running longer than 10 s is killed at the
   socket, the connection is discarded, and the error is a `*net.OpError` timeout, not a
   Postgres error or a context deadline.
2. **The timeout is reported as an internal error.** `server/internal/handlers/results/handler.go`
   `handleListError` maps every unknown error to `WriteInternalError` (500
   `INTERNAL_ERROR`, captured by `errorreport`). A database that is momentarily too slow is
   a retryable condition, not a bug: it should neither page as an exception nor look like a
   crash in the dashboard. Every other handler has the same default branch.
3. **The list query got slow on a large dev `results` table.** `ListResults` /
   `applyResultsFilter` (`postgres.go`, ordered by `period_start DESC, uid DESC`, relying on
   the partial `results_raw_idx` / `results_aggregated_idx`) is designed to be a single index
   range scan. Something on dev defeats it (stale statistics, a filter combination that
   straddles the raw/rollup split, bloat, or compaction lagging). Unknown until an
   `EXPLAIN (ANALYZE, BUFFERS)` runs on the real data.
4. `CountResultsByPeriodType` is table-wide by design (gauge sampler only), 0.5-1.5 s per
   call on dev, and shows up in the slow-query log every time.

## Why a spec

- A changed API behaviour: a new status code (503) and error code on the results endpoint,
  probably on every endpoint if done in `base`; OpenAPI and the dashboard's error handling
  follow.
- The slow-query part needs an investigation on a real database before any change, and its
  fix may be an index (a migration).

## Proposal

1. **Investigate first.** _Moved to fclairamb/solidping-business#193 (needs access to the dev database; autopilot). Not part of this spec any more._ Original text: Capture the slow results list statements from the logs (the
   `statement` field of `slow SQL query`), run `EXPLAIN (ANALYZE, BUFFERS)` on the dev
   database, and record the plan in this spec. Fix what it shows: a missing `ANALYZE` /
   autovacuum setting, an index, or a query shape. Add a Postgres test in the style of
   `chart_results_plan_postgres_test.go` asserting the fixed plan uses the index.
2. **Classify DB timeouts as retryable.** Add a helper in `server/internal/handlers/base`
   (for example `IsTransientDBError(err) bool`: a `net.Error` with `Timeout()`,
   `context.DeadlineExceeded`, pgdriver `57014` query_canceled) and make
   `WriteInternalError` answer **503 `SERVICE_BUSY`** with `Retry-After` and a "try again"
   message for those, logged at WARN and not captured by `errorreport`. Test: a handler
   returning a wrapped `*net.OpError{Err: timeout}` gets 503, a plain error still gets 500.
3. **Make the production read timeout explicit.** Pass `pgdriver.WithReadTimeout` from a
   config value (default unchanged, 10 s) so an operator can raise it, documented next to the
   other DB settings.
4. **Cheaper period-type gauge.** On Postgres, estimate the tier counts instead of
   `COUNT(*) … GROUP BY period_type` (for instance `reltuples` of the two partial indexes,
   which split exactly on `period_type = 'raw'`), keeping the exact count on SQLite. Only if
   the gauge consumers accept raw vs rollup granularity: see the open question.

## Open questions

1. **Where does the 503 mapping live?** Recommended: in `base.WriteInternalError`, so every
   endpoint gets it at once. Trade-off: broader blast radius (every handler's OpenAPI gains a
   503), versus fixing only `results` and leaving the same 500 everywhere else.
2. **Period-type gauge granularity.** Recommended: keep the exact per-tier count but sample
   it less often (it only feeds a gauge). Trade-off: the `reltuples` estimate is free but
   collapses the rollup tiers into one number.

## Resolved open questions

1. Map a DB read timeout / context deadline to a retryable 503 in `base.WriteInternalError`, so every endpoint gets it at once. (autopilot: recommended answer)
2. Keep the exact per-tier count of the period-type gauge, but sample it less often. (autopilot: recommended answer)

## Closing the issue

This spec covers the remaining item of fclairamb/solidping-business#190 (the issue was closed
when this spec and the direct fixes were committed). The implementing PR body cites it as
`fclairamb/solidping-business#190`. When the spec is archived to `specs/done/`, verify the
issue is closed and, if it was reopened, close it by hand:

    gh issue close 190 --repo fclairamb/solidping-business --comment "Implemented by <PR or commit>; spec: <archived spec path>"
