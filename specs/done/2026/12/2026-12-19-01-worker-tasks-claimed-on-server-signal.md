---
model: opus
effort: high
---

# Workers claim worker tasks only when the server signals work, never on a timer

GitHub Issue: https://github.com/fclairamb/solidping/issues/1630

## Source

Florent (#1630, 2026-12-18). An idle agent sends `POST /api/v1/agent/tasks/claim` every 15 to 18 s per task kind and per slot, whether or not there is work, and a scan started from the dashboard waits up to 18 s (or a whole `SP_AGENT_MAX_IDLE` window) for its first chunk. Decision taken in the issue: a worker never starts a task claim on its own; it claims only after the server said there is work (over the WebSocket for an agent, through the notifier for the in-process worker). The issue lists the server-side moments that must raise the signal, the compatibility rules and the tests below. The report is accurate; one detail is refined under Problem (the `jobs-available` doc claim).

## Problem

Worker side, `server/internal/checkworker/tasks/loop.go`:

- `Loop.Run` (`loop.go:69-94`) starts one `claimLoop` goroutine per executor and per slot. Executors are `crawl`, `rewrap`, `rewrap_verify`, plus `discovery` on agents.
- `claimLoop` (`loop.go:96-113`) claims, and on an empty answer, an error or a 404 calls `sleep` (`loop.go:117-134`): `DefaultIdleDelay` (15 s, `loop.go:22`) plus up to 20 % jitter, or the agent's idle window through `IdleDelayFunc` (`checkworker/worker.go:357-360`, `backend/ws_tasks.go:55-59`).
- Nothing wakes it. `jobs-available` frames only reach `WSBackend.Hints()` subscribers (`backend/ws.go:599-608`, `ws.go:1210-1218`), which is the check fetcher.

Server side, every task becomes claimable through a path that raises no event:

- Inserts: `workertasks.Service.create` (`workertasks/service.go:127-174`), called by the discovery plan job (`jobs/jobtypes/job_network_discovery_agent_plan.go:78`), the re-seal (`rewraptask/server.go:480-489`) and its verification (`rewraptask/verify.go:193-205`), and the crawl run (`crawltask/server.go:165-169`).
- Crawl jobs only become tasks inside a claim: `claimRow` runs each kind's `Materialize` (`workertasks/service.go:241-266`), and `crawltask.Server.materialize` (`crawltask/server.go:92-131`) picks bulk crawl jobs whose `scheduled_at` is due or whose `run_requested_at` is set. With no claim, a due crawl never starts.
- Time-driven re-claimability: `release` sets a future `not_before` (`service.go:527-553`, deferral at `service.go:361`); `FailSlice` sets `not_before = now + SliceRetryDelay` (`service.go:782`); a dead worker's lease (`LeaseDuration` 2 min, `workertasks/types.go:26`) expires and the row becomes claimable again (`claimRowIn`, `service.go:288-291`).
- The agent connection (`handlers/agentws/handler.go:1106-1114`) listens only to `check.created` and forwards it as `jobs-available` (`handler.go:1336-1340`).
- `notifier.ReconnectNotifier` (`notifier/notifier.go:68-80`, `notifier/postgres.go:240-270`) tells listeners the Postgres `LISTEN` session was re-established, events in between may be lost.

The doc claim to check: `web/docs/docs/features/private-locations.md:780-783` says `jobs-available` hints are per instance. That is wrong on Postgres: `checks/service.go:4303-4315` calls `eventNotifier.Notify`, and `notifier/postgres.go:160` issues a `NOTIFY` every replica's listener receives, so an agent on replica A is nudged by a check created through replica B. It is only true on SQLite (single instance by construction, `notifier/local.go`). The page must be fixed.

Older agents ignore an unknown frame type: `readPump` (`backend/ws.go:1199-1233`) falls to `default: // ignore` for an uncorrelated frame it does not know, so a new frame type is backward compatible.

## Why a spec

- A changed WebSocket protocol (new frame or field, identity-hello flag) with its JSON schemas and protocol doc.
- Several subsystems: the task loop, the agent backend, the agentws handler, `workertasks`, `crawltask`, the notifier, plus a new server watcher.
- Correctness hinges on concurrency: with no poll behind it, a lost wakeup means a task is never claimed.

## Proposal

### 1. The signal (protocol)

- New server frame `tasks-available` (`agents.MsgTypeTasksAvailable` in `server/internal/agents/protocol.go`, next to `MsgTypeJobsAvailable` at `protocol.go:68`), with an optional `kinds` array (`ServerFrame.Kinds []string \`json:"kinds,omitempty"\``). Absent or empty means "any kind". It is a nudge, never a count: the claim stays the authority.
- New identity-hello flag `ServerFrame.SignalsTasks bool \`json:"signalsTasks,omitempty"\`` next to `NoWorkerTasks` (`protocol.go:379-383`), set to `true` in `identityHello` (`handlers/agentws/handler.go:1018-1035`).
- Update `server/internal/agents/schema/server-frame.schema.json` and `web/docs/docs/internal/agent-websocket-protocol.md` (frame table at line 339, a `#### tasks-available` section beside `#### jobs-available` at line 446, the hello fields, the sequence diagram near line 643).

### 2. Worker side (`server/internal/checkworker/tasks/`)

- Add to `tasks.go` an optional interface the client implements:
  ```go
  // Signaler is a Client whose server signals claimable tasks. Signals
  // returns a channel that receives the kinds with work (nil: any kind);
  // SignalsTasks reports whether the server announced the signal.
  type Signaler interface {
      TaskSignals() <-chan []string
      SignalsTasks() bool
  }
  ```
- `Loop.Run`: when the client is a `Signaler` and `SignalsTasks()` is true, run the signal-driven mode; otherwise keep today's timer loop unchanged (older server).
- Signal-driven mode, per executor: one dispatcher holding a `pending` flag and a generation counter, and `Slots` workers.
  - A signal whose `kinds` is empty or contains the executor's kind sets `pending`, bumps the generation and wakes every idle slot.
  - An idle slot with `pending` set claims. A claim → run it, then claim again (end of the same drain). An empty answer → clear `pending` only if the generation has not moved since that claim started (otherwise a signal arrived during the claim: claim again). An error → keep `pending` and retry after a short backoff (the existing `IdleDelay`), so a transient HTTP failure does not lose the signal.
  - A signal while every slot is busy just leaves `pending` set: the first slot to free claims.
  - No timer anywhere else: `sleep` and `IdleDelayFunc` are only used by the legacy mode.
- The signal channel coalesces (buffer 1, non-blocking send that drops when a signal is already queued, merging kinds into "any" on overflow), so a burst never blocks the reader and never loses the last signal.

### 3. Agent backend (`server/internal/checkworker/backend/`)

- `WSBackend` stores `hello.SignalsTasks` beside `noWorkerTasks` (`ws.go:1056`).
- `readPump` (`ws.go:1210`) dispatches `MsgTypeTasksAvailable` to the task signal channel.
- `HTTPTaskClient` (`ws_tasks.go`) implements `Signaler`. While the WebSocket is down no signal arrives, so the agent claims nothing; heartbeat/step/finish/fail stay on HTTP, unchanged. After a reconnect the server's post-hello signal (step 4) restarts the drain.
- `DirectTaskClient` (`direct_tasks.go`) implements `Signaler` on the notifier: it listens to the `worker_task.available` event (step 4), filters on its identity (region served, see `crawltask.scopeJobs` rules for cloud workers) and on `ReconnectEvents()` (treated as "any kind"). `SignalsTasks()` is always true in-process.

### 4. Server side

- **Event.** Add `notifier` event type `worker_task.available` with payload `{"org": "...", "region": "...", "kind": "..."}` (org empty for a cloud task). Emit it, best-effort and after commit, from:
  - `workertasks.Service.create` when a row was inserted. For the `CreateIfNone` call inside a claim transaction (`crawltask/server.go:169`) the claiming worker takes it in the same transaction, no event needed, but emitting it is harmless.
  - `release`, `Step` (row back to pending with `not_before = now`, `service.go:664`) and `FailSlice` (`service.go:782`): they also wake the watcher (it must recompute its sleep).
  - The check/crawl paths that make a crawl job due now: run-now (`run_requested_at` set) and crawl check create/update. Emit with `kind = crawl` and the job's org/region.
  - The service gets the notifier through a setter (`SetNotifier`), wired in `internal/app/server.go` next to `workertasks.NewService` (`server.go:450`).
- **Agent connection** (`handlers/agentws/handler.go`): subscribe to `worker_task.available` beside `check.created` (before the hello, same reason as the comment at `handler.go:1095-1105`), and forward a `tasks-available` frame with `kinds: [kind]` when the payload's org and region match the agent's (skip system agents, which get `NoWorkerTasks`). Right after the identity hello, run one `HasClaimable(org, region)` query (pending or expired-lease tasks with `not_before <= now`, or due crawl jobs per `scopeJobs`) and send a `tasks-available` when it finds something. Subscribe to `ReconnectEvents()` when the notifier implements it and send an unscoped `tasks-available` on each reconnect.
- **Watcher** (new `server/internal/workertasks/watcher.go`, one per replica, started in `internal/app/server.go`): loops on
  1. one query: the (organization, region, kind) groups that are claimable now (pending with `not_before <= now`, claimed with `lease_until < now`, both with `updated_at >= now - WorkerTaskStaleAfter`), plus the (org, region) of bulk crawl jobs due now with no live task (the `materialize` predicate of `crawltask/server.go:99-118`);
  2. a local fan-out (not a `NOTIFY`: every replica runs its own watcher and covers its own connections) to the agent connections and in-process workers concerned, through an in-process channel the agentws handler and `DirectTaskClient` subscribe to;
  3. sleep until the earliest future `not_before` / `lease_until` / crawl `scheduled_at`, or until a `worker_task.available` event, capped at 1 minute so a clock skew or a missed event never strands a task.
  To avoid re-signalling a group every minute while its claimable work is refused (for example an org with no connected agent), the watcher remembers the last signal per group and only re-signals a group after its next-earliest moment changes or after 5 minutes.
- **Docs**: fix `web/docs/docs/features/private-locations.md:780-783` (`jobs-available` reaches every replica on Postgres, per instance only on SQLite) and describe the task signal there.

### Compatibility

- New agent, older server: no `signalsTasks` in the hello → legacy timer loop.
- Older agent, new server: ignores `tasks-available` (`ws.go:1231`) and keeps polling; the claim route is unchanged.
- Several replicas: inserts and state changes travel over `NOTIFY`; time-driven work is found by each replica's watcher for its own connections.

## Tests

- `server/internal/checkworker/tasks/loop_test.go`:
  - an idle loop in signal mode sends no claim over several (fake-clock or short real) idle periods; positive control: one signal gives exactly one drain (claims until the first empty answer);
  - a signal received while every slot is busy leads to a claim when a slot frees;
  - a signal arriving during an in-flight empty claim is not lost (generation check);
  - a claim error keeps the signal and retries;
  - a client that is not a `Signaler`, or whose `SignalsTasks()` is false, still polls on the timer.
- `server/internal/handlers/agentws/` (new `task_signal_test.go`):
  - a discovery scan created for the agent's org and region gets its first chunk claimed within a second (frame received, then the claim);
  - a task of another org or region sends no frame (negative case);
  - an agent that reconnects receives `tasks-available` after the hello when a task was created while it was away, and none when nothing is claimable;
  - the hello carries `signalsTasks: true`, and `noWorkerTasks` agents get no `tasks-available`.
- `server/internal/workertasks/` (watcher tests, SQLite and `service_postgres_test.go`):
  - a crawl job that becomes due is signalled with no claim sent before the signal, then run;
  - a slice that failed is signalled once its `not_before` is reached; a task whose worker died is signalled to another agent once its lease expired;
  - the watcher sleeps until the earliest deadline and wakes early on a `worker_task.available` event.
- Postgres multi-replica (`service_postgres_test.go` or the agentws Postgres harness): a task created through replica B's notifier is claimed by an agent connected to replica A.

## Open questions

1. **Frame shape.** Recommended: a new `tasks-available` frame with optional `kinds` (older agents ignore it, `ws.go:1231`). Alternative: an optional `kinds` field on `jobs-available`; it saves a type but wakes the check fetcher of every older and newer agent for task-only events, costing one empty check claim each time.
2. **Watcher safety cap.** Recommended: cap the watcher's sleep at 1 minute (one query per replica per minute, independent of the agent count) as a net against missed events and clock skew. Alternative: no cap, pure deadline-driven sleep as the issue suggests; cheaper but a lost `NOTIFY` outside a listener reconnect would strand a task until the next event.

## Resolved open questions

1. **Frame shape.** Add a new `tasks-available` WebSocket frame with an optional `kinds` field; older agents ignore it. Do not extend `jobs-available`. (autopilot: recommended answer)
2. **Watcher safety cap.** Cap the watcher's sleep at 1 minute (one query per replica per minute, independent of the agent count) as a net against missed events and clock skew. (autopilot: recommended answer)

## Closing the issue

This spec closes #1630. The implementing PR body **must** carry one `Closes #1630` line so the squash-merge closes it. When the spec is archived to `specs/done/`, verify the issue is closed and, if the merge did not close it, close it by hand:

    gh issue close 1630 --comment "Implemented by <PR or commit>; spec: <archived spec path>"
