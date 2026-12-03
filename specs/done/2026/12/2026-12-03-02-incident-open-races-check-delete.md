---
model: opus
effort: high
---

# An incident opened while its check is being deleted stays active forever

GitHub Issue: https://github.com/fclairamb/solidping-business/issues/143

## Source

Seen once in production: a check was soft-deleted, and 68 ms later a result
that was already in flight opened a new incident on it. That incident is still
active days later (`state = 1`, no `resolved_at`, no `resolution_type`), it is
the only active incident on a deleted check, and it counts as open on the
dashboard and status views. Its `incident.created` notification job then failed
with `check not found: sql: no rows in result set`, logged as
`level=ERROR msg="Job failed" … retryable=false permanent=false`, and the
escalation and reminder paths log `failed to load check` (WARN) for it. No
"resolved" notification will ever follow.

The report is right on the root cause (a read-then-insert race) and on the
expected behaviour.

## Problem

The guard added by spec 2026-10-08-02 is a check-then-act:

- `server/internal/handlers/incidents/service.go:1639` calls `checkWasDeleted`
  (`:1659`), which reads `deleted_at` with `GetCheckIncludingDeleted`, outside
  any transaction.
- Then `createIncident` (`:1521`) inserts the row through `db.CreateIncident`
  (`server/internal/db/postgres/postgres.go:4090`, sqlite `sqlite.go:4061`), a
  plain `INSERT` wrapped in the per-org number retry loop
  (`server/internal/db/incidentnumber.go:117`).
- `DeleteCheck` (`postgres.go:2524`, `sqlite.go:2501`) sets `deleted_at` and
  resolves the check's **active** incidents in one transaction.

Interleaving that leaks an orphan: guard reads "not deleted" → `DeleteCheck`
commits (no active incident to resolve yet) → the insert commits an active
incident on a deleted check. Nothing ever resolves it: results stop for the
deleted check, and `DeleteCheck` already ran.

Same race on the reopen path: `tryReopenIncident` (`service.go:~1715`) finds a
recently resolved incident and `reopenIncident` sets it back to active. If
`DeleteCheck` commits between the guard and that update, the reopen can even
pick the incident `DeleteCheck` just resolved as `check_deleted` (it matches
`FindRecentlyResolvedIncidentByCheckUID`, `postgres.go:4180`, which does not
filter on `resolution_type`) and flip it back to active.

A conditional `INSERT … WHERE EXISTS (live check)` alone is not enough on
PostgreSQL at READ COMMITTED: if the delete transaction is still uncommitted
when the insert runs, the insert sees a live check, and `DeleteCheck`'s
incident `UPDATE`, whose snapshot predates the insert's commit, misses it. The
two writers have to conflict on a row lock.

The notification side: `job_notification.go:165` wraps a missing check in
`ErrCheckNotFound`, a plain error, so the worker logs it at ERROR
(`jobworker/worker.go:569-571`) although retrying can never help.

## Why a spec

- Correctness hinges on concurrency (transaction isolation and row locks on
  two engines).
- A data backfill: the orphans already in the database need resolving.

## Proposal

1. **Serialize incident open/reopen with `DeleteCheck` on the check row.**
   Add a DB method (both engines, `db.Service` interface) that runs a callback
   in a transaction after locking the live check row:
   `WithLiveCheckLock(ctx, checkUID, fn func(ctx) error) (deleted bool, err error)`
   (name free). PostgreSQL: `SELECT 1 FROM checks WHERE uid = ? AND
   deleted_at IS NULL FOR SHARE`; no row → `deleted = true`, `fn` not called.
   `DeleteCheck`'s `UPDATE checks` already takes the row's exclusive lock, so a
   concurrent open waits for the delete to commit and then sees `deleted_at`,
   and a delete waits for the open to commit and then its incident `UPDATE`
   (a later statement, fresh snapshot) sees the new incident. SQLite: one
   writer at a time; run the same read inside the write transaction
   (`BEGIN IMMEDIATE` or the engine's existing write-tx helper) so the read and
   the insert are atomic.
   - The incident `INSERT` (with its number retry loop) and the reopen `UPDATE`
     must run inside that transaction, on the tx handle (the context-carried tx
     pattern of `dbctx`, if that is how other tx-scoped writes work). On
     PostgreSQL a unique violation aborts the transaction: each number attempt
     needs a savepoint, or the retry loop must wrap the whole locked
     transaction. Pick one and test the collision path.
   - Side effects (events, screenshot, traceroute, rollup, publication) stay
     after the commit, as today.
   - Replace `checkWasDeleted` by this; keep the INFO "Skipping incident open:
     check was deleted" log.
2. **Never reopen a `check_deleted` incident**: add
   `resolution_type IS DISTINCT FROM 'check_deleted'` (sqlite: `IS NOT`) to
   `FindRecentlyResolvedIncidentByCheckUID` on both engines.
3. **Notification for a vanished check is a permanent outcome.** In
   `job_notification.go`, when the check lookup returns `sql.ErrNoRows`, return
   `jobdef.NewPermanentError(...)` (logged WARN), keeping `ErrCheckNotFound`
   in the chain. Same for the escalation step job if it has the same shape.
4. **Backfill**: a data-only migration in both engines (next migration number)
   that resolves active, non-deleted incidents whose check is soft-deleted:
   `state = resolved`, `resolved_at = checks.deleted_at` (or now if later is
   needed for `resolved_at >= started_at`), `resolution_type = 'check_deleted'`,
   `updated_at = now`. Down migration: no-op. No notification is sent for them.

### Tests

- Deterministic race test (PostgreSQL, the dbcontract / postgres test
  harness): hold `DeleteCheck`'s transaction open after its `UPDATE checks`
  (a hook or a manual tx doing the same statements), start the incident open in
  a goroutine, assert it blocks, commit the delete, assert no incident was
  created. And the reverse order: lock taken by the open, delete waits, then
  the new incident is resolved as `check_deleted`. Must fail before the fix.
- SQLite: the same scenario, sequentially where the engine serializes writers.
- Reopen: a `check_deleted` incident within the cooldown is never reopened.
- Number collision inside the locked transaction still retries and succeeds.
- Notification job: deleted check → `jobdef.IsPermanent(err)`.
- Migration: an orphan fixture is resolved with `check_deleted`; a live
  incident on a live check is untouched.

## Closing the issue

This spec closes fclairamb/solidping-business#143. The implementing PR body
**must** carry `Closes fclairamb/solidping-business#143`. When the spec is
archived to `specs/done/`, verify the issue is closed and, if not, close it by
hand:

    gh issue close 143 --repo fclairamb/solidping-business --comment "Implemented by <PR or commit>; spec: <archived spec path>"
