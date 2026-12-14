# MQTT passive listening: alert when a topic goes silent

> **CANCELLED 2026-12-13 — superseded by
> [`2026-12-13-07-mqtt-listening-through-a-broker-check`](../done/2026/12/2026-12-13-07-mqtt-listening-through-a-broker-check.md).**
> Florent chose to carry the long-lived connection on an ordinary `mqtt` check that other checks
> reference, in place of the `check_listeners` table and its `Sync` and `Report` routes. The
> comparison is in that spec, under "Why not the listener table".

## Source

Issue #1410, part 2. Florent, 2026-12-12: "can you tell me how you will design [#1410]?", then
"create a PR with a spec" on the proposal. In `backlog/` because one decision is open (end of
this file) and because it is delivered in phases.

Depends on `specs/todos/2026-12-13-01-mqtt-check-broker-from-integration.md`.

## Why

The `mqtt` check opens a connection per run and waits for one message within its timeout (30 s at
most). That fits retained topics and devices that answer a request. It does not fit a device that
publishes every few minutes without retain (Zigbee2MQTT, Tasmota and ESPHome sensors): the run
almost never sees a message. Users want "alert me when this sensor said nothing for 15 minutes",
which is the heartbeat check with MQTT as the transport.

## Design

### Two roles

- A **listener** holds long-lived subscriptions and turns matching messages into signals. It is to
  MQTT what the HTTP ingest (`handlers/heartbeat`) is to the heartbeat check.
- The existing `PassiveEvaluator` on the jobs node (spec 2026-09-25-04) decides "overdue". Its
  overdue and grace logic is reused; only the rules of "Listener gaps" below are new.

### Data model

A new passive check type, `mqtt-listen` (name: open decision 1). Passivity is decided by type
everywhere (`CheckType.IsPassive`, the claim exclusion, the checks-per-minute demand, the single
NULL-region evaluation job), so a third `mode` of `mqtt` would need every one of those to read the
config.

Config (camelCase):

| Key | Meaning |
|---|---|
| `connectionUid` | the broker of an MQTT integration, or the explicit `host`, `port`, `username`, `password`, `tls`, `verifySsl` of the `mqtt` check |
| `topic` | topic filter, `+` and `#` allowed, required |
| `waitForPath` | optional JSONPath: messages that are not JSON or lack it are ignored |
| `jsonPathAssertions` | optional assertion tree on each accepted message |
| `outputPaths` | optional, values kept from the latest accepted message (PR #1415) |
| `countRetained` | default `false`: a retained message is not a beat (see Failure modes) |

The check's period is the allowed silence, as for the heartbeat check. The check's regions say
where the listener runs, because reaching a broker is a property of the region (a LAN broker is
only reachable from an agent). The evaluation job stays NULL-region.

One new table, `check_listeners`, one row per (organization, region, listener type, endpoint):
`uid`, `organization_uid`, `region`, `type` (`mqtt` here), `endpoint_key` (for MQTT, a hash of
host, port, username and TLS settings),
`lease_worker_uid`, `lease_expires_at`, `listening_since`, `connected`, `last_error`,
`updated_at`. The lease makes one worker of the region the holder and the others standby.

### Why a listener table (decided by Florent, 2026-12-13)

Two alternatives were weighed and set aside:

- **State on the integration row.** A check with explicit host settings has no integration, one
  integration used from two regions needs two leases, and a write every pass would race with
  settings edits.
- **No table, reuse `check_jobs`.** The listening check as an ordinary scheduled job that reads
  the worker's in-memory listener: no migration, no lease, agents almost for free. Rejected
  because a listener is a thing of its own, with its own state and, later, its own settings. It
  also delays detection when jobs move between workers, and opens one connection per worker.

`check_listeners` is the home of what is specific to listening. A later inbound listener (a bound
IP and port that devices push to, as `heartbeatpush` does today from server settings) would be a
row of another `type` with its address in new columns. None is added now.

### Migration

One new table and no change to an existing one. It goes as a `SECTION: check-listeners` in the
unreleased migration file of each engine. PostgreSQL:

```sql
create table if not exists check_listeners (
  uid               uuid primary key,
  organization_uid  uuid not null references organizations(uid) on delete cascade,
  region            text not null,
  type              text not null,
  endpoint_key      text not null,
  lease_worker_uid  uuid references workers(uid) on delete set null,
  lease_expires_at  timestamptz,
  listening_since   timestamptz,
  connected         boolean not null default false,
  last_error        text,
  created_at        timestamptz not null default now(),
  updated_at        timestamptz not null default now()
);
create unique index if not exists check_listeners_endpoint_idx
  on check_listeners (organization_uid, region, type, endpoint_key);
create index if not exists check_listeners_region_lease_idx
  on check_listeners (region, lease_expires_at);
```

plus the `comment on` statements the conventions require. SQLite is the same with `text` for the
uuid and timestamp columns and `integer` for `connected`. The down file drops the table.

- Rows are upserted by the reconcile pass and deleted when no enabled check uses the endpoint, so
  the table stays small (one row per connection that should exist).
- `endpoint_key` is a hash and holds no credential. The endpoint itself is read from the checks.
- `listening_since` is NULL while nobody is subscribed. It is set when the holder's subscriptions
  are in place and reset to NULL on a takeover, which is what lets the evaluator tell silence from
  a gap.
- `lease_worker_uid` references `workers`. An agent holds a lease under the worker row it already
  has (see "Worker and agent implementation"), so phase B needs no schema change.
- The link from a check to its listener is not stored: the framework recomputes the endpoint key
  from the check config, so no column is added to `checks`.

Taking or renewing a lease is one statement, safe on both engines:

```sql
update check_listeners
   set lease_worker_uid = :worker,
       lease_expires_at = :now + :lease,
       listening_since  = case when lease_worker_uid = :worker then listening_since else null end,
       updated_at       = :now
 where uid = :uid
   and (lease_worker_uid is null or lease_worker_uid = :worker or lease_expires_at < :now);
```

### Listener framework

Nothing in the lease, the reconcile pass, the flush of signals or the "silence only counts while
subscribed" rule is specific to MQTT. Any later listening check (a Kafka or AMQP consumer, a
WebSocket or NATS subscription, IMAP IDLE) needs the same four things. They are therefore built
once, in a `checklistener` package, and MQTT is its first driver:

- The **framework** owns the `check_listeners` table and its leases, the reconcile pass and its
  interval, the grouping of checks by endpoint, the signal flush and its rate bound, the
  `listening_since` bookkeeping, the per-organization limit, the metrics and the agent routes.
- A **driver** is registered per listener type and implements a small interface: the endpoint key
  of a check, `Open(endpoint)`, `Sync(subscriptions)`, `Close()`, and a callback that hands the
  framework each accepted message with its verdict.
- A check type declares that it is listener-backed in its `CheckTypeMeta` (and is passive), so the
  evaluator rules below apply to every such type without naming MQTT.

Settings, table, metrics and the entitlement limit carry no `mqtt` in their name. Only the config
keys of the check and the driver are MQTT-specific.

### Worker and agent implementation

A listener is neither a check job nor a worker task. A check job runs and ends. A worker task
(`workertasks`, spec 2026-10-22-02) is the closest existing mechanism, but it is built for finite
work cut in slices: `Step` hands the task back to any worker, a heartbeat carries no data, its
slots are shared with crawls, a slice is given up after three claims, and its parent must be a
check or a job. What is reused is its **pattern and plumbing**: the worker pulls and the server
never pushes, one loop runs in workers and agents alike, and only the client differs.

**One loop, two clients.** `checklistener.Loop` starts next to the task loop in every process
that has at least one driver. It talks to the server through a `Client` interface with two
implementations, as `tasks.Client` has: `DirectClient` (cloud worker, calls the service
in-process) and `HTTPClient` (agent, signed POSTs with the agent's key, never the WebSocket).

**Two calls.**

| Call | When | Worker sends | Server does and answers |
|---|---|---|---|
| `Sync` | every reconcile interval, and at once on a hint | the listeners it holds, each with the revision it runs | In one transaction: creates the missing `check_listeners` rows for the enabled listening checks in the worker's scope, takes or renews the leases, and returns the listeners to hold (endpoint, credentials, subscriptions per check, revision) and those to drop |
| `Report` | every flush interval, and at once on a change of verdict or of connection state | signals (each with its own time), `connected`, `lastError`, `listeningSince` | Checks the lease (fenced update), writes the signals as result rows through the path heartbeat beats use, updates the row. Answers "gone" when the lease is lost: the worker closes that listener |

The reconcile pass is therefore the `Sync` call. The server builds the wanted set; the worker
never reads checks by itself, which is what lets the same code run in an agent with no database.

- **Scope** is the worker-task rule (`WorkerIdentity`): a cloud worker serves every organization
  of its public region and never a private one; an agent serves its own organization in its exact
  region.
- **Capacity**: a process holds at most `SP_LISTENERS_MAX_PER_WORKER` listeners (default 200).
  `Sync` takes no new lease beyond it, so the load spreads over the workers of a region.
- **Revision**: a hash of what the server would send for a listener (endpoint, settings,
  subscriptions). It is computed at each `Sync`, not stored: the worker sends the one it runs and
  gets the full assignment back only when it differs.
- **Hints**: an in-process worker runs `Sync` at once on a check or integration change event. An
  agent does it on the "jobs available" frame it already receives. Without a hint, a change
  waits for the next interval.
- **Credentials**: in-process, the resolved settings are merged in memory. For an agent they are
  sealed to its region, as a check's secrets are, and never cross the wire in clear.
- **Capability**: a process advertises `listen-<type>` for each driver it has (`listen-mqtt`).
  The server offers a listener only to a worker that advertises its type. An agent that predates
  the feature never syncs, and its checks read "Not monitored".
- **Agent routes**: `POST /api/v1/agent/listeners/sync` and
  `POST /api/v1/agent/listeners/:uid/report`, in a `handlers/agentlisteners` package modelled on
  `handlers/agenttasks` (same signature check, 404 from an old server read as "not supported").
- **Lease owner**: `lease_worker_uid` is the worker row an agent already has, the one its check
  jobs are leased under.
- **Server link lost**: an agent keeps its broker connection and buffers signals (bounded). If its
  lease is still its own when the link returns, it reports them with their times and nothing was
  missed. If another agent took the lease, its report is answered "gone" and it drops them.
- **Shutdown**: the loop sends a last `Report` and releases its leases, so a standby takes over at
  its next `Sync` instead of waiting for the lease to expire.

Drivers register at startup, like `tasks.Register`. A driver is the only type-specific code in
the process: the loop owns the batching of signals, the flush, the buffer and the calls.

### MQTT driver

Runs inside the check worker (in-process workers in phase A, agents in phase B).

- **Reconcile** (framework): at every reconcile interval (30 s by default, see "Reconcile
  interval") and on a hint, the loop calls `Sync`, then the driver opens, updates or closes
  connections and subscriptions to match what the server returned.
- **One connection per organization and broker**, never shared between organizations. Clean
  session, QoS 0, client ID `solidping-<worker slug>-<hash>`, paho auto-reconnect, resubscribe in
  the connect handler. Dials go through the worker's egress guard and the incoming packet cap
  (spec 2026-12-12-03).
- **Routing**: an incoming message is matched in memory against the topic filters of the checks on
  that connection, then against `waitForPath` and the assertions.
- **Signals**: never one row per message. The listener keeps the latest accepted message per check
  in memory and writes at most one signal per check per flush interval (period / 6, 10 s minimum).
  A change of verdict (assertions start or stop failing) is written at once. A signal is a result
  row like a heartbeat beat: status `up` or `down`, output `messageTopic`, the payload capped at
  8 KB, the `outputPaths` values, and `messagesSinceLastSignal`.
- **Credential change**: reconcile compares the broker identity and a hash of the resolved
  settings, and reconnects when they differ.

### Connection reuse by the `mqtt` check (Florent, 2026-12-13)

The MQTT driver does not open connections itself. It asks a per-worker **connection manager**,
keyed by organization and endpoint (host, port, username, TLS settings, and a hash of the
password). The existing `mqtt` check uses the same manager, so on a worker that already holds a
connection to a broker, a run of the check costs no new connection.

- **No pinning of jobs.** The claim query is not changed and a check is not tied to a worker. The
  association is the other way round: the check uses the connection of whichever worker runs it.
  A worker with no connection to that broker opens one, and keeps it for an idle time (two
  periods of the check, 10 minutes at most) so the next run finds it. With one worker per region,
  or one agent in a private location, every run reuses.
- **Subscribe mode reuses.** The run adds its topic filter to the shared connection, publishes
  its request if any, waits for its message and removes the filter. Filters are reference-counted,
  so a run never unsubscribes a topic a listening check or another run still needs. A new
  SUBSCRIBE makes the broker send the retained message again, so "retained messages count" keeps
  its meaning.
- **Roundtrip mode never reuses.** Its job is to prove that the broker accepts a new connection:
  TCP, TLS handshake, certificate, authentication. A long-lived connection would hide an expired
  certificate, a changed password or a full client table. It keeps its own connection per run.
- **A broken shared connection is the run's problem.** The run reconnects within its own timeout
  and reports the connection error if that fails, so a stopped broker is reported as today.
- **`reuseConnection: false`** on a subscribe check forces a connection per run, for a user who
  wants subscribe mode to test the connection too.
- **Not pooled:** a check dialed through a tunnel (`tunnelCheckUid`), whose connection belongs to
  the tunnel of that run.
- Result output says `connectionReused: true` and omits the connect-time metric on such runs.

What this buys: no TLS handshake per run, and one client slot per worker on devices and brokers
that accept few clients. What it costs: a subscribe check no longer notices, by itself, that new
connections are refused while the old one lives. The docs recommend one roundtrip check per
broker for that, the same check listening checks depend on.

### Reconcile interval

Change events are the fast path: a check created, edited, paused or deleted reaches the listener
within a second. The periodic pass exists for what events cannot cover:

- **Lease renewal and takeover.** The holder renews its lease at each pass, and a standby sees an
  expired lease there. A crashed worker sends no event, so only a timer lets another worker take
  over.
- **Missed events.** Events are best effort. A worker that was restarting or cut from the database
  when a check changed would otherwise keep a wrong subscription until its next restart.
- **Changes with no event on the check.** A credential change on the integration, a region change,
  a check type denied by policy.
- **Agents (phase B).** An agent has no access to the event bus: the periodic pass is how it
  learns its assignments.

The interval belongs to the framework, so it applies to every listener type, present and future:
`SP_LISTENERS_RECONCILE_INTERVAL` (koanf `listeners.reconcile_interval`), a Go
duration, default `30s`, accepted from `5s` to `5m`. A value outside the range stops the server at
startup with a message naming the variable, like the other validated settings.

Three delays derive from it, and nothing else in the design is a separate timer:

| Delay | Value | With the default |
|---|---|---|
| A change with no event (credentials, missed event) is applied within | 1 interval | 30 s |
| Lease duration, so takeover after a crash happens within | 3 intervals (+ 1 for the standby's own pass) | 90 s to 2 min |
| "Not monitored" is declared after no listener for | 3 intervals | 90 s |

A shorter interval makes takeover faster and costs one indexed query and one lease renewal per
worker and per pass. A longer one is cheaper and slows takeover. The allowed silence of a check
should stay above the lease duration: saving a check whose period is under 3 intervals is accepted
with a warning in the response and on the check form, because a crash could then delay its `down`
by up to the takeover time (never cause a false one, see "Listener gaps").

The interval is a server setting. An agent receives it from the server with its assignments, so
one value applies to the whole deployment.

Documented in `web/docs/` (configuration reference and the MQTT listening page, with the table
above), in `wiki/runbooks/operations-gotchas.md` (how takeover time follows from it) and in the
config example.

### Evaluation

`PassiveEvaluator` handles `mqtt-listen` like heartbeat, with these messages:

- A signal within the period: `up`, "Message received".
- Latest signal `down`: `down`, "Last message failed its assertions", with the evaluated tree.
- No signal within the period while a listener was subscribed: `down`, "No message on <topic>
  for <duration>".
- Never any signal: same rule as a heartbeat check that was never pinged.

### Failure modes

- **Listener gaps (restart, deploy, lease takeover).** Silence only counts while a listener was
  subscribed: the evaluator measures the silence from the later of the last signal and
  `listening_since`. A shutdown releases the lease so a standby takes it at its next reconcile.
  No false `down` from a restart.
- **No listener at all** (no worker in the region, type denied by policy) for more than
  3 reconcile intervals: `error`, "Not monitored: no listener in region <region>". Never `down`.
- **Broker unreachable or auth refused.** The listener sets `connected = false` and `last_error`,
  and writes an `error` signal. The evaluation reads "Broker unreachable: <error>", not "No
  message". It still alerts. The docs recommend a roundtrip `mqtt` check of the broker as a
  dependency of the listening checks, so one broker outage opens one incident.
- **Retained messages.** The broker replays them at every subscribe, which would fake a beat after
  each reconnect. They are ignored unless `countRetained` is true.
- **Several regions.** Each region writes its own signals. The evaluator takes the newest.
- **High-rate topics.** The flush interval bounds the writes. A per-connection rate limit drops
  messages above it and counts the drops in a Prometheus metric.
- **Hosted service.** A new entitlement limit, `maxListeners` (listener connections per organization, all listener types together),
  enforced when a check is saved. It is added to the OSS entitlements payload first, then to
  `solidping-billing`, which rejects unknown fields in the other direction.

### Observability

Prometheus, labelled by listener type: connections by state, messages received, matched, dropped, signals written, reconnects.
The check page shows the listener state (connected since, last error) from `check_listeners`.

## Phases

- **A. In-process listener.** The type, the table, the listener in in-process check workers, the
  evaluator rules, dashboard form, samples, docs. Covers self-hosted installs and brokers the
  server's egress policy allows.
- **A2. Connection reuse.** The connection manager shared with the `mqtt` check in subscribe
  mode, in-process and on agents (it needs no protocol change: the pool lives in the process that
  runs the job). Can ship before or after A, the manager is the common piece.
- **B. Agents.** The listener inside the agent, for LAN brokers on the hosted service. The loop
  and the drivers are the ones of phase A: this phase adds the `HTTPClient`, the two signed
  routes, the sealing of credentials to the agent's region and the signal buffer. An agent that
  predates it does not advertise the capability, and the check reads "Not monitored" there.
  Android agent: a later look, a phone may not keep a connection open.
- **C. Extras.** Uptime Kuma import of its MQTT monitors into this type where they fit; Home
  Assistant discovery of the listening checks through the MQTT channel.

Each phase is its own PR. Phase A is split into `todos/` specs when the decision below is made.

## Acceptance criteria (phase A)

- [ ] A check on a non-retained topic that publishes every minute stays `up`; stopping the
      publisher turns it `down` after the period, with the silence duration in the message.
- [ ] Restarting the worker during a quiet period shorter than the period gives no `down`.
- [ ] Stopping every worker of the region gives `error` "Not monitored", never `down`.
- [ ] A stopped broker gives "Broker unreachable", and the check recovers alone when it returns.
- [ ] A retained message replayed at reconnect is not a beat by default.
- [ ] Two checks of one organization on one broker share one connection; two organizations never
      do.
- [ ] 100 messages per second on a matched topic write at most one signal per flush interval.
- [ ] Two workers in a region: one holds the lease; killing it moves the lease without `down`.
- [ ] A password change on the integration reconnects within one reconcile interval.
- [ ] `SP_LISTENERS_RECONCILE_INTERVAL` changes the pass, the lease duration and the
      "Not monitored" delay together; a value outside `5s` to `5m` refuses to start.
- [ ] The interval and the delays that derive from it are in the docs configuration reference.
- [ ] The framework has no import of the MQTT driver and no `mqtt` in its settings, table or
      metric names; a fake driver in its tests exercises lease, reconcile, flush and gaps.
- [ ] (A2) Two subscribe checks and one listening check on one broker and one worker hold one
      connection; a roundtrip check on the same broker opens its own.
- [ ] (A2) A subscribe run that ends does not remove a filter another check still uses.
- [ ] (A2) Stopping the broker turns a reusing subscribe check `down` with the connection error
      within one run.
- [ ] Tests run against a real broker (testcontainers), with a positive control for every
      "no false down" assertion.

## Decisions

- **Listener placement: in the check workers** (Florent, 2026-12-13: "A listener has to be running
  on the worker's for sure"). The listener runs in the check workers of the check's regions, and
  in agents in phase B. A single listener on the jobs node next to `PassiveEvaluator` was set
  aside: it reaches no LAN broker and ties every connection to one node.
- **Listeners get their own table** (Florent, 2026-12-13): see "Why a listener table".

## Open decision

1. **New type or `mode: listen` on `mqtt`.** Proposed: a new type, for the reasons under "Data
   model". Name: `mqtt-listen` (like `private-location`) or `mqtt_listen` (like `freebox_line`).
