---
model: opus
effort: high
pr: own
automerge: false
---

# Alert when an MQTT topic goes silent, by listening through a broker check

## Problem

Issue #1410, part 2. Depends on `specs/todos/2026-12-13-01-mqtt-check-broker-from-integration.md`.

- The `mqtt` check opens a connection per run and waits for one message within its timeout, 30 s
  at most (`server/internal/checkers/checkmqtt/checker.go:48`, `subscribe.go:47`).
- That fits retained topics and devices that answer a request. It does not fit a device that
  publishes every few minutes without retain (Zigbee2MQTT, Tasmota and ESPHome sensors): the run
  almost never sees a message.
- Users want "alert me when this sensor said nothing for 15 minutes", which is the heartbeat check
  with MQTT as the transport. That needs a connection that stays open between runs, and nothing
  keeps one today except the per-check HTTP pool (`checkers/checkerdef/keepalive.go:60`), which is a cache.
- Nothing ties a check to a worker either. A job is claimed per run by any worker of its region
  (`checkworker/checkjobsvc/service.go:316`), so what one worker heard on a kept connection would
  be lost when the next run lands on another.

Design chosen by Florent on 2026-12-13 (see "Decisions"): the long-lived connection is carried by
an ordinary `mqtt` check, the **broker check**, that other checks reference, the way `ssh` and
`socks5` checks are referenced for tunnels (`tunnelCheckUid`, `handlers/checks/tunnel.go:77`).

## Proposal

This spec is phase A: in-process workers. Later phases are under "Out of scope".
Paths without a prefix are under `server/internal/`. Line numbers are those of `main` on
2026-12-13.

1. **Config keys.**
   - `shareConnection` (boolean, default `false`, dashboard label "Usable by other checks") on the
     `mqtt` check: `checkers/checkmqtt/config/config.go:54` (struct), `:95` (`FromMap`), `:289`
     (`Validate`).
   - A new passive check type `mqtt-listen` (open question 1), declared in
     `checkers/checkerdef/types.go` next to `CheckTypeMQTT` (`:259`) and added to `IsPassive`
     (`:346`) and `PassiveCheckTypes` (`:372`). Passivity is decided by type everywhere (claim
     exclusion, checks-per-minute demand, the NULL-region evaluation job). Its config:

     | Key | Meaning |
     |---|---|
     | `brokerCheckUid` | the broker check it listens through, required. No host setting of its own |
     | `topic` | topic filter, `+` and `#` allowed, required |
     | `waitForPath` | optional JSONPath: messages that are not JSON or lack it are ignored |
     | `jsonPathAssertions` | optional assertion tree on each accepted message |
     | `outputPaths` | optional, values kept from the latest accepted message (PR #1415) |
     | `countRetained` | default `false`: a retained message is not a beat |

   - The period of an `mqtt-listen` check is the allowed silence, as for the heartbeat check. It
     has no listening region of its own: it listens wherever its broker check runs.

2. **Reference rules**, on create and on PATCH, in a new `handlers/checks/broker.go` modelled on
   `validateTunnelConfig` (`handlers/checks/tunnel.go:77`):
   - The referenced check is in the same organization, not deleted, of type `mqtt`, with
     `shareConnection` on. A broker check cannot itself carry `brokerCheckUid` (no chain).
   - Turning `shareConnection` off, or deleting the broker check, is refused while a check
     references it, with the list of those checks (as `assertNotUsedAsTunnel`, `tunnel.go:237`,
     does with `ErrTunnelInUse`, `:20`).
   - At most 200 listening checks per broker check.
   - Saving a listening check whose period is under 3 periods of its broker check is accepted
     with a warning in the response and on the form.

3. **Connection registry, common with HTTP keep-alive.** Move the mechanics of the HTTP pool (the
   map keyed by check uid, the sweep, the max age, the idle eviction, the discard, the metrics:
   `checkers/checkerdef/keepalive.go:31-34`, `:100`, `:106`, `:146`) into a shared registry with two
   classes of entry. HTTP `reuseConnections` keeps its behaviour and its tests. The classes share
   the code, not the policy: an HTTP entry is a cache (losing it costs a handshake), a broker
   entry is state (losing it costs messages).

   | | Evictable (HTTP, today) | Pinned (broker check) |
   |---|---|---|
   | Created by | a run of a check with `reuseConnections` | a run of a check with `shareConnection` |
   | Used by | that check only | that check and the checks that reference it |
   | No run for a while | closed after 3 min | closed after 2 periods of its check |
   | Unclean probe | discarded | reconnected inside the same run |
   | Tunnel | not pooled (`keepalive.go:108`) | the entry owns its tunnel chain |
   | Room | first to go if a cap per process is ever added | never closed for room |

4. **A run of a broker check** (`checkers/checkmqtt/checker.go:48`, when `shareConnection` is on). The job
   carries, next to its own config, the list of the enabled listening checks attached to it (uid,
   topic filter, `waitForPath`, assertions, `countRetained`, `outputPaths`). The server builds
   that list at claim time, where it resolves `${param:}` values
   (`checkworker/checkjobsvc/paramrefs.go:33`).
   1. **Connect if needed.** No live entry, or the resolved settings differ from the ones the
      entry was opened with: connect (clean session, QoS 0, client ID
      `solidping-<worker slug>-<check uid prefix>-<generation>`) and set `connectedSince`. Dials
      keep going through the egress guard and the incoming packet cap (spec 2026-12-12-03).
   2. **Sync filters** with the list in the job. Filters are reference-counted.
   3. **Probe on the kept connection**, in the check's mode: roundtrip (`checker.go:232`)
      publishes and reads back on a per-run topic, subscribe waits for its message.
   4. **Drain.** For each attached listening check: time of the last accepted message, its
      verdict, the count since the previous run, the payload (8 KB cap) and the `outputPaths`
      values.
   5. **Result.** The check's own status, with `connectedSince`, `connectionReused` and the
      number of attached checks in the output. The drained signals travel beside it in a new
      field of `SubmitResultRequest` (`checkworker/backend/backend.go:31`), 256 KB at most
      (payloads are dropped first, times and verdicts are kept).

   Between runs, the paho callbacks match each incoming message against the filters, apply
   `waitForPath` and the assertions (`subscribe.go:112`, `judgeMessage`), and keep only the
   latest accepted message per listening check in memory. Nothing is written per message. Paho
   reconnects and resubscribes by itself; a reconnect resets `connectedSince`. A retained message
   is ignored unless `countRetained` is true.

5. **Signals.** The result pipeline writes each signal as a result row of its listening check,
   through the path a heartbeat beat uses (`handlers/heartbeat/service.go:289`, `recordBeat`), at
   the time the message was received: status `up` or `down`, output `messageTopic`, the payload,
   the `outputPaths` values and `messagesSinceLastSignal`. If the release is refused because
   another worker took the job (`ErrJobClaimedByAnother`), the signals are dropped with it.

6. **Sticky claim.** The job of a broker check, and only that job, sticks to the worker that
   holds its connection. One nullable column and one partial index, as a
   `SECTION: check-jobs-sticky-worker` in the unreleased migration files
   (`server/internal/db/{postgres,sqlite}/migrations/059_v0_69_0.tx.{up,down}.sql`, or the next
   number if a tag contains 059 by then), and a `StickyWorkerUID` field next to `LeaseWorkerUID`
   (`db/models/check_job.go:32`).

   PostgreSQL, up:

   ```sql
   alter table check_jobs
     add column if not exists sticky_worker_uid uuid references workers(uid) on delete set null;
   comment on column check_jobs.sticky_worker_uid is
     'Worker that holds the kept connection of a broker check. Only that worker may claim the job until scheduled_at + lease margin. NULL for every other job.';
   create index if not exists check_jobs_sticky_worker_idx
     on check_jobs (sticky_worker_uid) where sticky_worker_uid is not null;
   ```

   SQLite, up:

   ```sql
   alter table check_jobs
     add column sticky_worker_uid text references workers(uid) on delete set null; -- worker holding the kept connection of a broker check, NULL for every other job
   create index if not exists check_jobs_sticky_worker_idx
     on check_jobs (sticky_worker_uid) where sticky_worker_uid is not null;
   ```

   Down, both engines (`if exists` on the column for PostgreSQL only):

   ```sql
   drop index if exists check_jobs_sticky_worker_idx;
   alter table check_jobs drop column sticky_worker_uid;
   ```

   - **Set** in the release statement of a broker check's run (`checkworker/checkjobsvc/service.go:1282`,
     `:1452`), to the worker that submitted it.
   - **Read** by one more condition in every claim query that carries the lease predicate
     (`service.go:837`, `:932`, `:1034`, `:1122`; not `:772`, the passive claim), on the row
     itself:
     `sticky_worker_uid is null or sticky_worker_uid = :worker or scheduled_at < :now - :margin`,
     where the margin is the existing lease margin (`SP_CHECKERS_LEASE_MARGIN`, 30 s by default).
   - **Cleared** by `ReleaseWorkerLeases` (`service.go:1359`) on a clean shutdown, and when
     `shareConnection` is turned off.
   - The index serves the two lookups by worker (that clearing, and the `on delete set null`).
     The claim queries do not need it.
   - Takeover after a crash therefore happens at most one period plus the margin after the last
     run. A holder that lost the job gets no more runs, and its entry is closed by the "no run
     for 2 periods" rule.

7. **Evaluation.** `PassiveEvaluator` stays the only judge, on the jobs node (spec 2026-09-25-04).
   In `passiveVerdict` (`checkworker/worker.go:2429`), an `mqtt-listen` job reads the last signal
   of the check (`LastSignals`, `checkworker/backend/direct.go:399`), as for a heartbeat, and the latest
   result of the broker check in each of its regions.
   - A region **covers** the check when the broker check's latest result there is `up` and
     younger than 2 of its periods. Its `connectedSince` says since when.
   - Silence is measured from the later of the last signal and the earliest `connectedSince`
     among the covering regions.

   | Situation | Status | Message |
   |---|---|---|
   | A signal within the period | `up` | "Message received" |
   | Latest signal failed its assertions | `down` | "Last message failed its assertions", with the evaluated tree |
   | No signal within the period while a region covered it | `down` | "No message on <topic> for <duration>" |
   | No covering region | `error` | "Not listening: broker check <name> is down" or "has not run since <time>", with a `broker_check_failed` marker in the output, like `tunnel_failed`. Never `down` |
   | Never any signal | | the rule of a heartbeat check that was never pinged |

8. **Tunnels.** A broker check may carry `tunnelCheckUid` like any `mqtt` check
   (`SupportsTunnel`, `checkers/checkerdef/types.go:537`). `setupTunnel` (`checkworker/tunnel.go:37`) hands
   the chain to the pinned entry, and the deferred `close` (`checkworker/worker.go:1619`) is
   skipped for it. A live entry skips tunnel setup. A hop that dies drops the connection; the
   next run opens a new chain and `connectedSince` restarts.

9. **Quotas.** No code: the broker check is an active check and counts in checks per minute like
   any other, a listening check is passive and counts nothing there, and both count in
   `maxChecks`. No new entitlement, so `solidping-billing` is not touched.

10. **Observability.** Prometheus: kept connections by class and state, messages received and
    matched, signals written, reconnects, sticky takeovers.

11. **Dashboard.** Read the design reference first.
    - `mqtt` check form (`web/dash0/src/components/checks/form/types/`): the "Usable by other
      checks" switch with its hint.
    - New `mqtt-listen` form: a broker check picker with "Create a broker check" inline, the
      topic filter, the allowed silence, the three message options, the retained switch, and the
      warning of step 2.
    - Broker check page: "Connected since" and a "Used by" list. Listening check page: a link to
      its broker check and "Covered since".
    - Pausing or deleting a broker check that others use shows the list of those checks.

12. **Docs, samples, changelog.** `web/docs/docs/features/check-types.md` (the `mqtt` option, the
    new type, the timings table below, the connection reuse section at `:68`), a guide next to
    `web/docs/docs/guides/3d-printers.md`, check samples for the new type, OpenAPI and
    `wiki/api-specification/`, and a `CHANGELOG.md` entry.

    | Delay | Value | Broker check every minute |
    |---|---|---|
    | A message becomes a signal within | 1 period | 1 min |
    | A changed or new topic filter is applied within | 1 period | 1 min |
    | Takeover after a worker crash | 1 period + lease margin | 1 min 30 s |
    | "Not listening" is declared after | 2 periods without an `up` result | 2 min |
    | Smallest sensible allowed silence | 3 periods | 3 min |

13. **Connection renewal**, only if open question 2 says "in this spec". A kept connection hides
    what only a new one shows (expired certificate, changed password, full client table). At the
    max age (10 min, `keepAliveMaxAge`, `checkers/checkerdef/keepalive.go:32`) the pinned entry opens a
    new connection first, moves the subscriptions, then closes the old one. A failed renewal
    turns the broker check `down` while the old connection keeps listening. A retained message
    replayed by a renewal is never a beat, even with `countRetained`.

## Tests

Against a real broker (testcontainers), with a positive control for every "no false down"
assertion.

- `server/internal/checkers/checkmqtt/` (new `share_test.go`):
  - a broker check with one attached filter reports a signal for a message published between
    two runs, and none when nothing was published (negative case);
  - 100 messages per second on a matched topic give one signal per run;
  - a retained message replayed at reconnect is not a signal by default, and is one with
    `countRetained`;
  - a filter changed between two runs is applied at the second run;
  - stopping the broker gives a `down` run, and the run after it returns reconnects with a new
    `connectedSince`.
- `server/internal/checkers/checkerdef/` (registry): a pinned entry survives the idle sweep that
  closes an evictable one, and is closed after 2 periods without a run. The existing HTTP
  keep-alive tests pass unchanged.
- `server/internal/checkworker/checkjobsvc/` (claim, SQLite and PostgreSQL layers):
  - a job sticky to worker A is not returned to worker B before `scheduled_at + margin`, on
    `ClaimJobs`, `ClaimJobsForCheck` and `ClaimJobsForAgent` (negative case), and is after it;
  - a job with a NULL sticky worker is claimed as today (positive control);
  - `ReleaseWorkerLeases` clears the column.
- `server/internal/checkworker/` (evaluator):
  - a listening check stays `up` while signals arrive, and goes `down` with the silence duration
    after its period;
  - the holder restarts during a quiet time shorter than the allowed silence: no `down`;
  - two workers, the holder is killed: the job moves within one period plus the margin, with no
    `down` on the listening check;
  - the broker check is `down`: the listening check is `error` "Not listening", never `down`,
    and recovers alone;
  - a broker check behind an `ssh` tunnel keeps one tunnel between runs; killing the bastion
    gives `tunnel_failed` on the broker check and "Not listening" on the others.
- `server/internal/handlers/checks/` (references): another organization's check, a check without
  `shareConnection`, a chain, a 201st listening check, deleting a broker check in use and turning
  `shareConnection` off while in use are each refused; a valid reference is accepted.
- `web/dash0/e2e/`: creating a listening check with a broker check created inline, and the
  refused delete showing the list of checks.

## To verify

- Where the claim assembles tunnel hops and resolves `${param:}` for in-process jobs, to add the
  attached-checks list at the same place.
- Whether `recordBeat` can be called from the result pipeline as is, or needs a variant that
  takes the message time and skips the HTTP-specific parts.
- The exact file of the `mqtt` form in `web/dash0/src/components/checks/form/types/` (only
  `mqtt.test.ts` was located).
- That migration `059_v0_69_0` is still in no tag when the work starts
  (`git tag --contains`, AGENTS.md rule 4b).
- How "latest result of a check per region" is read elsewhere, to reuse it in `passiveVerdict`.

## Decisions

Florent, 2026-12-13, between this design and a listener table: "Anchor check, with my 3
corrections". His option, as first described:

> mqtt check is reused as-is but it has a new option "useable by other checks". mqtt passive
> checks must be connected to a check "useable by other checks". mqtt active checks can be
> connected to [one]. This means that when we allocate a check to a worker we also allocate all the
> other checks connected to it. It's not entirely different than what we have for HTTP/2 check and
> maybe we should declare a common structure to keep open connection states [...] we can for
> instance add an SSH tunnel on top of the MQTT passive connection.

The three corrections:

1. **Only the broker check sticks to a worker.** "Allocating a check to a worker" does not exist
   today, so it is added in its smallest form: one column, for one kind of job.
2. **Connected checks are not co-allocated.** A listening check stays evaluated on the jobs node,
   or the death of the holder would silence it. An active check is not pinned either: pinning
   would put a lookup of another job's holder in every claim, to save one CONNECT.
3. **One registry, two policies**, in place of priorities between HTTP and MQTT entries.

Earlier the same day: the connection is held in the check workers and in agents, never on the
jobs node ("A listener has to be running on the worker's for sure").

Florent, 2026-12-13, on the two open questions: the listening check is a new passive type,
`mqtt-listen` (not a third `mode` of `mqtt`), and connection renewal is left for a later spec.
Until then a changed password or an expired certificate is seen when the connection next drops:
the broker check then goes `down` and the listening checks say "Not listening".

The listener-table design is in `specs/cancelled/2026-12-13-02-mqtt-passive-listening.md`. What
decided against it:

| | Listener table (cancelled) | Broker check |
|---|---|---|
| Broker down | a message on each listening check | one check `down`, its own incident, the others "Not listening" |
| To listen to one topic | 1 check | 2 checks (the form creates the broker check inline) |
| Schema | new table `check_listeners` | one column on `check_jobs` |
| New moving parts | a listener loop, `Sync` and `Report`, 2 agent routes, a reconcile setting | sticky claim, pinned entries in the registry |
| Claim query | untouched | one more condition, in every claim path |
| Signals and verdict changes | flushed at period / 6, verdict changes at once | once per period of the broker check |
| Tunnel | not supported | from the `mqtt` check |
| Checks per minute | nothing counted | the broker check counts as one check |
| Hosted limit | new `maxListeners` entitlement, OSS then billing | none |

## Out of scope

Each is its own spec and PR, filed when this one is done:

- **`brokerCheckUid` on active `mqtt` checks.** The check gets the broker's resolved settings and
  tunnel route at claim time, uses the kept connection when it runs on the worker that holds it,
  and connects by itself anywhere else. Its regions must be regions of the broker check (the
  tunnel region rules).
- **Agents**, for LAN brokers on the hosted service: two optional protocol fields (the attached
  checks on `AgentJob`, `agents/protocol.go:289`, and the signals on the result) and a
  `mqtt-share` capability (`protocol.go:216`). No new route. Android agent: a later look.
- **Extras**: Uptime Kuma import of its MQTT monitors into these types where they fit; Home
  Assistant discovery of the listening checks through the MQTT channel.
- **Inbound listeners** (a bound IP and port that devices push to). The same model would fit an
  agent or a single node, with the sticky rule meaning "never leaves this worker". On the hosted
  service that job stays on the server (`server/internal/heartbeatpush/listener.go`).

## Implementation notes

Delivered for in-process workers. What differs from the proposal above, and why:

- **`listeningSince`.** The kept connection reports the later of its connect time and the last
  time a listener was attached or changed. Silence is counted from it, so a new check, a
  re-enabled one, a changed topic or a reopened connection each get a full period. The check's
  `updated_at` could not serve: status tracking bumps it.
- **One broker period of tolerance.** A message is on record when the broker check's next run
  ends, so a topic counts as silent after the listening period plus one broker period. The
  verdict is written once per period, like a heartbeat's, so the check goes down between that
  delay and one listening period later. The validate endpoint warns (`LISTEN_PERIOD_TIGHT`) under three broker periods; the write path
  does not refuse it.
- **Signals are written at submit time**, with the message time in `receivedAt`, and only when
  the job release succeeded: the signals of a lost job are dropped.
- **The sticky worker is set just before the release**, not inside the release statement, and
  only when it changes. A worker that stops closes its connections and frees its sticky jobs
  (`ReleaseStickyJobs`), without waiting for the lease margin.
- **No automatic reconnection in the MQTT client.** A lost connection is seen by the next run,
  which reconnects and reports a new `connectedSince`, so the broker check is `down` for that
  run instead of hiding the cut.
- **Kept connections are keyed by worker and check**, so two in-process workers of two regions
  each hold their own.
- **Probe messages are ignored by listeners** (payload prefix `solidping-check-`): a `#` filter
  would otherwise hear every roundtrip of the broker check.
- **`shareConnection` is refused on private locations** until agents carry the attached checks.
  Turning it off while listening checks use the check is a validation error that names them.
- **Wording**: `Message on time`, `Listening on <topic>`, `No message on <topic> for <duration>`,
  `Last message failed its assertions`, `Not listening: <reason>`.
- **Tests** use an in-process MQTT broker (`checkmqtt/mqtttest`), not testcontainers, so they run
  in the `-short` layer: the kept connection (`share_test.go`), the registry (`pinned_test.go`),
  the sticky claim on SQLite and PostgreSQL (`sticky_claim_test.go`), signals and coverage
  (`direct_broker_test.go`), the verdict table (`mqtt_listen_evaluation_test.go`), a worker
  running a broker check end to end (`mqtt_listen_e2e_test.go`), the reference rules
  (`handlers/checks/broker_test.go`) and the dashboard flow (`e2e/check-mqtt-listen.spec.ts`).
  Not covered by a test: two live workers with the holder killed (the claim rule and the release
  at stop are tested separately), and the dashboard creating the broker check inline (the form
  links to the checks instead).
