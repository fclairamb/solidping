# MQTT passive listening: alert when a topic goes silent

## Source

Issue #1410, part 2. Florent, 2026-12-12: "can you tell me how you will design [#1410]?", then
"create a PR with a spec" on the proposal. In `backlog/` because two decisions are open (end of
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

One new table, `mqtt_listeners`, one row per (organization, region, broker identity):
`uid`, `organization_uid`, `region`, `broker_key` (hash of host, port, username, TLS settings),
`lease_worker_uid`, `lease_expires_at`, `listening_since`, `connected`, `last_error`,
`updated_at`. The lease makes one worker of the region the holder and the others standby.

### Listener

Runs inside the check worker (in-process workers in phase A, agents in phase B).

- **Reconcile** every 30 s and on check or integration change events: load the enabled
  `mqtt-listen` checks of the worker's regions, group them by broker identity, take or renew the
  leases, then open, update or close connections and subscriptions to match.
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
- **Hosted service.** A new entitlement limit, `maxMqttListeners` (connections per organization),
  enforced when a check is saved. It is added to the OSS entitlements payload first, then to
  `solidping-billing`, which rejects unknown fields in the other direction.

### Observability

Prometheus: connections by state, messages received, matched, dropped, signals written, reconnects.
The check page shows the listener state (connected since, last error) from `mqtt_listeners`.

## Phases

- **A. In-process listener.** The type, the table, the listener in in-process check workers, the
  evaluator rules, dashboard form, samples, docs. Covers self-hosted installs and brokers the
  server's egress policy allows.
- **B. Agents.** The listener inside the agent, for LAN brokers on the hosted service. New agent
  protocol frames: listener assignments (public config plus region-sealed credentials) down,
  signals up. An agent that predates them does not advertise the capability, and the check reads
  "Not monitored" there. Android agent: a later look, a phone may not keep a connection open.
- **C. Extras.** Uptime Kuma import of its MQTT monitors into this type where they fit; Home
  Assistant discovery of the listening checks through the MQTT channel.

Each phase is its own PR. Phase A is split into `todos/` specs when the decisions below are made.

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
- [ ] Tests run against a real broker (testcontainers), with a positive control for every
      "no false down" assertion.

## Open decisions

1. **New type or `mode: listen` on `mqtt`.** Proposed: a new type, for the reasons under "Data
   model". Name: `mqtt-listen` (like `private-location`) or `mqtt_listen` (like `freebox_line`).
2. **Listener placement.** Proposed: in the check workers of the check's regions. The alternative
   is a single listener on the jobs node next to `PassiveEvaluator`: simpler (no lease per region),
   but it reaches no LAN broker and ties every connection to one node.
