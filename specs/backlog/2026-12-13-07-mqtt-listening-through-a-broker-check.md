# MQTT listening through a broker check (alternative to the listener table)

## Source

Issue #1410, part 2. Florent, 2026-12-13, after reading `2026-12-13-02-mqtt-passive-listening.md`:

> mqtt check is reused as-is but it has a new option "useable by other checks". mqtt passive
> checks must be connected to a check "useable by other checks". mqtt active checks can be
> connected to [one]. This means that when we allocate a check to a worker we also allocate all the
> other checks connected to it. It's not entirely different than what we have for HTTP/2 check and
> maybe we should declare a common structure to keep open connection states [...] we can for
> instance add an SSH tunnel on top of the MQTT passive connection.

This file writes that option down, with three amendments (listed at the end), so the two designs
can be compared. **Only one is kept**: the other moves to `specs/cancelled/`. The "Why", the
config of the listening check and the evaluation messages of spec 02 apply here unchanged and are
not repeated.

Depends on `specs/todos/2026-12-13-01-mqtt-check-broker-from-integration.md`.

## The idea

The long-lived connection is not a new kind of object. It is an ordinary `mqtt` check, the
**broker check**, that keeps its connection open between runs. Listening checks attach their topic
filters to it. Each run of the broker check tests the kept connection and brings back what was
heard since the previous run. The jobs node keeps deciding "silent for too long".

`ssh` and `socks5` checks already work this way for tunnels: a check that other checks reference
(`tunnelCheckUid`), with its own status and incident, validated on save, refused on delete while
in use (`ErrTunnelInUse`).

## What the user sees

| Where | Change |
|---|---|
| `mqtt` check | new option `shareConnection` ("Usable by other checks"), off by default |
| `mqtt-listen` check (passive) | `brokerCheckUid` (required) in place of any host setting, then `topic`, `waitForPath`, `jsonPathAssertions`, `outputPaths`, `countRetained` as in spec 02 |
| `mqtt` check | may set `brokerCheckUid` in place of `host`, `port`, credentials, TLS and `connectionUid` |
| Broker check page | "Used by" list of the checks attached to it, and "Connected since" |
| Listening check form | a broker picker with "Create a broker check" inline, so listening to one topic is one form |

Reference rules, on create and on PATCH, modelled on `validateTunnelConfig`:

- The referenced check is in the same organization, not deleted, of type `mqtt`, with
  `shareConnection` on. A broker check cannot itself carry `brokerCheckUid` (no chain).
- An active check that references a broker check runs only in regions the broker check runs in
  (the tunnel region rules, for the same reason: its secrets are sealed to those regions).
- A listening check has no listening region of its own: it listens wherever its broker check runs.
- Turning `shareConnection` off, or deleting the broker check, is refused while a check
  references it, with the list of those checks.

## Design

### Connection registry, common with HTTP keep-alive

`reuseConnections` on HTTP checks (issue #1291) already keeps a connection between runs, in a
process-wide pool keyed by check uid (`checkerdef.KeepAlive`, `checkhttp/keepalive.go`). Its
mechanics (the map, the sweep, the max age, the idle eviction, the discard, the metrics) move to a
shared registry with two classes of entry. The classes share the code, not the policy: an HTTP
entry is a cache (losing it costs a handshake), a broker entry is state (losing it costs data).

| | Evictable (HTTP, today) | Pinned (broker check) |
|---|---|---|
| Created by | a run of a check with `reuseConnections` | a run of a check with `shareConnection` |
| Used by | that check only | that check and the checks that reference it |
| No run for a while | closed after 3 min | closed after 2 periods of its check |
| Max age (10 min) | dropped, the next run dials again | renewed: new connection first, subscriptions moved, old one closed |
| Unclean probe | discarded | reconnected inside the same run |
| Tunnel | not pooled (the tunnel ends with the run) | the entry owns its tunnel chain |
| Room | first to go if a cap per process is ever added | never closed for room |

The last row is what "MQTT has a higher priority" becomes. There is no cap today.

### What a run of the broker check does

The job carries, next to its own config, the list of the enabled listening checks attached to it
(uid, topic filter, `waitForPath`, assertions, `countRetained`, `outputPaths`). The server builds
that list at claim time, the way it assembles tunnel hops per claim.

1. **Connect if needed.** No live entry, or the resolved settings differ from the ones the entry
   was opened with: open the tunnel chain if `tunnelCheckUid` is set, connect (clean session,
   QoS 0, client ID `solidping-<worker slug>-<check uid prefix>-<generation>`), set
   `connectedSince`. A live entry skips tunnel setup entirely.
2. **Sync filters** with the list in the job. Filters are reference-counted.
3. **Probe on the kept connection**, in the check's mode: roundtrip publishes and reads back on a
   per-run topic, subscribe waits for its message. This proves the connection is alive and the
   broker routes.
4. **Drain.** For each attached listening check: time of the last accepted message, its verdict,
   the count since the previous run, the payload (8 KB cap) and the `outputPaths` values.
5. **Result.** The check's own status, with `connectedSince`, `connectionReused` and the number of
   attached checks in the output. The drained signals travel beside it in the same submission,
   256 KB at most (payloads are dropped first, times and verdicts are kept).

Between runs, the paho callbacks match each incoming message against the filters, apply
`waitForPath` and the assertions, and keep only the latest accepted message per listening check in
memory. Nothing is written per message, so a topic at 100 messages per second costs one signal
per period of the broker check. Paho reconnects and resubscribes by itself; a reconnect resets
`connectedSince`.

On the server, the result pipeline writes each signal as a result row of its listening check,
through the path a heartbeat beat uses, at the time the message was received. If the release is
refused because another worker took the job (`ErrJobClaimedByAnother`), the signals are dropped
with it.

### Sticky claim: the one change to scheduling

Nothing ties a check to a worker today. A job is claimed per run by any worker of its region
(`ClaimJobs`, `FOR UPDATE SKIP LOCKED`). That suits the HTTP pool, where a worker without a
connection only pays a handshake. It breaks a broker check: what worker A heard is reported only
if A runs the job again. So the job of a broker check, and only that job, sticks to its holder.

One nullable column, in the unreleased migration file of each engine:

```sql
alter table check_jobs
  add column if not exists sticky_worker_uid uuid references workers(uid) on delete set null;
comment on column check_jobs.sticky_worker_uid is
  'Worker that holds the kept connection of a broker check. Only that worker may claim the job until scheduled_at + lease margin. NULL for every other job.';
```

- **Set** in the release statement of a broker check's run, to the worker that submitted it.
- **Read** by one more condition in every claim query, on the row itself (no join):
  `sticky_worker_uid is null or sticky_worker_uid = :worker or scheduled_at < :now - :margin`,
  where the margin is the existing lease margin (`SP_CHECKERS_LEASE_MARGIN`, 30 s by default).
- **Cleared** by `ReleaseWorkerLeases` on a clean shutdown, so another worker takes the job at
  its next tick, and when `shareConnection` is turned off.
- **Agents**: the server claims on the agent's behalf under the agent's worker row, so the same
  condition keeps a broker check on one agent when a private location has two.

Takeover after a crash therefore happens at most one period plus the margin after the last run. A
holder that lost the job (it was slow, another worker took over) gets no more runs, and its entry
is closed by the "no run for 2 periods" rule.

### Evaluation of a listening check

`PassiveEvaluator` stays the only judge, on the jobs node (spec 2026-09-25-04): a dead worker must
never be able to silence a dead-man's switch. For an `mqtt-listen` job it reads the last signal of
the check, as for a heartbeat, and the latest result of the broker check in each of its regions.

- A region **covers** the check when the broker check's latest result there is `up` and younger
  than 2 of its periods. Its `connectedSince` says since when.
- Silence is measured from the later of the last signal and the earliest `connectedSince` among
  the covering regions. A restart, a takeover or a reconnect never gives a false `down`.
- No covering region: `error`, "Not listening: broker check <name> is down" or "has not run since
  <time>", with a `broker_check_failed` marker in the output, like `tunnel_failed`. Never `down`.
- Otherwise the messages of spec 02 ("Message received", "Last message failed its assertions",
  "No message on <topic> for <duration>").

Saving a listening check whose period is under 3 periods of its broker check is accepted with a
warning: signals arrive once per broker period, and a crash delays them by the takeover time.

### Active checks that reference a broker check

An `mqtt` check with `brokerCheckUid` gets the broker's resolved settings (and its tunnel route)
at claim time. It is **not pinned** to the holder: when it runs on the worker that holds the
entry, it uses the kept connection (subscribe mode adds and removes its own filter, roundtrip
publishes on its per-run topic) and reports `connectionReused: true`. Anywhere else it connects by
itself, as today. With one worker per region, or one agent in a private location, every run
reuses.

### Tunnels

A broker check may carry `tunnelCheckUid` like any `mqtt` check, and so the listening checks
attached to it listen through an SSH bastion or a SOCKS5 proxy with no setting of their own.
`setupTunnel` hands the chain to the pinned entry instead of closing it after the run. A hop that
dies drops the connection; the next run opens a new chain and `connectedSince` restarts.

### Agents

No new route and no new loop: the broker check is an ordinary job, and the registry lives in the
process that runs it. The protocol gains two optional fields, the attached checks on the job and
the signals on the result. An agent advertises a `mqtt-share` capability; the server offers a
broker check only to agents that have it. Android agent: a later look, a phone may not keep a
connection open.

### Timings

Every delay follows from the period of the broker check, chosen per broker by the user. There is
no server-wide listener setting.

| Delay | Value | Broker check every minute |
|---|---|---|
| A message becomes a signal within | 1 period | 1 min |
| A changed or new topic filter is applied within | 1 period | 1 min |
| Takeover after a worker crash | 1 period + lease margin | 1 min 30 s |
| "Not listening" is declared after | 2 periods without an `up` result | 2 min |
| Smallest sensible allowed silence | 3 periods | 3 min |

### Failure modes

- **A kept connection hides what only a new one shows** (expired certificate, changed password,
  full client table). The renewal at max age covers it: a failed renewal turns the broker check
  `down` while the old connection keeps listening. A retained message replayed by a renewal is
  never a beat, even with `countRetained`.
- **Two holders for a moment** (a slow holder, then a takeover): two connections listen, only the
  new holder's signals are accepted, the old entry closes after 2 periods.
- **Broker check paused or disabled**: its entry closes, and its listening checks read "Not
  listening". Pausing a broker check that others use asks for confirmation in the dashboard.
- **Broker check in several regions**: each region listens and reports. The evaluator takes the
  newest signal, which makes listening redundant by adding a region.
- **Many attached checks**: 200 listening checks per broker check at most, checked on save.

### Quotas

The broker check is an active check and counts in checks per minute as one (regions × 60 s /
period). Listening checks are passive and count nothing there, as heartbeat checks. Both count in
`maxChecks`. No new entitlement: connections per organization are bounded by its broker checks,
so `solidping-billing` is not touched.

## Amendments to the option as first described

1. **Only the broker check sticks to a worker.** "Allocating a check to a worker" does not exist
   today, so it is added in its smallest form: one column, for one kind of job.
2. **Connected checks are not co-allocated.** A listening check stays evaluated on the jobs node,
   or the death of the holder would silence it. An active check reuses the connection when it
   lands on the holder, and is not pinned: pinning would put a lookup of another job's holder in
   every claim, and starve dependents when the holder is busy, to save one CONNECT.
3. **One registry, two policies**, in place of priorities between HTTP and MQTT entries.

## Compared with the listener table (spec 02)

| | Listener table | Broker check |
|---|---|---|
| New for the user | a listening check type, a listener panel | a listening check type, one option on `mqtt` |
| Broker down | a message on each listening check | one check `down`, its own incident, the others "Not listening" |
| To listen to one topic | 1 check | 2 checks (the form creates the broker check inline) |
| Schema | new table `check_listeners` | one column on `check_jobs` |
| New moving parts | `checklistener` loop, `Sync` and `Report`, 2 agent routes, reconcile setting | sticky claim, pinned entries in the registry |
| Claim query | untouched | one more condition, in every claim path |
| Connections to one broker | one per organization and endpoint, found by hash | one per broker check, chosen by the user |
| Signals and verdict changes | flushed at period / 6, verdict changes at once | once per period of the broker check |
| Takeover after a crash | 3 reconcile intervals (90 s by default) | 1 broker period + 30 s |
| Tunnel | not supported | from the `mqtt` check, nothing to add on the listening check |
| Checks per minute | nothing counted | the broker check counts as one check |
| Hosted limit | new `maxListeners` entitlement, OSS then billing | none |
| Later inbound listener (bound IP and port) | a row of another type | a check of another type with `shareConnection` |

## Phases

- **A.** The registry (HTTP moved onto it with no change of behaviour), `shareConnection`, the
  sticky claim, `mqtt-listen` with `brokerCheckUid`, the evaluator rules, dashboard, samples,
  docs. In-process workers.
- **A2.** `brokerCheckUid` on active `mqtt` checks.
- **B.** Agents: the two protocol fields and the capability.
- **C.** Extras of spec 02 (Uptime Kuma import, Home Assistant discovery).

## Acceptance criteria (phase A)

- [ ] A listening check on a non-retained topic published every minute stays `up`; stopping the
      publisher turns it `down` after its period, with the silence duration in the message.
- [ ] Two workers in a region: every run of a broker check lands on the same worker; killing it
      moves the job within one period plus the margin, with no `down` on the listening checks.
- [ ] Stopping the broker turns the broker check `down` and its listening checks to `error` "Not
      listening", never `down`; all recover alone when it returns.
- [ ] Restarting the holder during a quiet time shorter than the allowed silence gives no `down`.
- [ ] 100 messages per second on a matched topic write one signal per broker period.
- [ ] A changed topic filter is applied at the next run of the broker check.
- [ ] A broker check behind an `ssh` tunnel keeps one tunnel open between runs; killing the
      bastion gives a `tunnel_failed` result on the broker check and "Not listening" on the others.
- [ ] A renewal with a wrong password turns the broker check `down` and loses no message.
- [ ] Deleting a broker check, or turning `shareConnection` off, is refused while it is in use.
- [ ] HTTP `reuseConnections` behaves as before on the shared registry (its tests unchanged).
- [ ] A claim never returns a sticky job to another worker before the margin, on every claim path
      (cloud, express, organization and system agents), SQLite and PostgreSQL.
- [ ] Tests run against a real broker (testcontainers), with a positive control for every "no
      false down" assertion.

## Open points

1. **Which design**: this one or spec 02 (Florent).
2. **Type name**, as in spec 02: `mqtt-listen` or `mqtt_listen`.
3. **Does `shareConnection` need the renewal in phase A**, or is "a kept connection does not test
   new logins" documented first and the renewal added later.
