---
sidebar_position: 1
title: Agent WebSocket protocol
description: Frame-by-frame reference of the WebSocket protocol between the SolidPing server and its agents (GET /api/v1/agent/ws).
---

# Agent WebSocket protocol

A private location runs checks with an agent: a process that dials out to the
SolidPing server over a WebSocket, claims check jobs, runs them and sends the
results back. The standard agent is the `solidping` binary itself
([private locations](/features/private-locations)). This page describes the
protocol it speaks on `GET /api/v1/agent/ws`. It is an internal protocol, but it
is versioned and stable enough for a third-party worker to implement it.

:::tip Most custom needs do not need a custom worker

To run a check SolidPing does not ship, keep the standard agent and add a
[check plugin](/features/plugins): a script, an executable, a Nagios plugin or an
HTTP service. The agent then handles enrollment, keys, sealing, leases and
upgrades for you, and the plugin only answers "is it up?". Write your own
worker only when the agent binary cannot run where you need it, or when you
want the probe to live inside an existing system.

:::

What you need to implement, in order of effort:

1. The connection: enrollment, signed reconnects, keepalive.
2. The claim loop: `claim`, `jobs`, `result`, `ack`.
3. The check types you support, with their config and result shapes.
4. Sealed secrets, if your checks use credentials.

A minimal worker in Python that does 1 to 3 for `tcp` checks, in under 400
lines, is in the repository:
[`examples/agent-worker-python`](https://github.com/solidping/solidping/tree/main/examples/agent-worker-python).
Read it next to this page.

Machine-readable JSON Schemas of the two frame envelopes are generated from the
server's Go types and tested against them, so they cannot drift:
[`client-frame.schema.json`](https://github.com/solidping/solidping/blob/main/server/internal/agents/schema/client-frame.schema.json)
(worker to server) and
[`server-frame.schema.json`](https://github.com/solidping/solidping/blob/main/server/internal/agents/schema/server-frame.schema.json)
(server to worker).

## Overview

- **Transport**: one WebSocket per worker at `GET /api/v1/agent/ws`, opened by
  the worker. Text messages, one JSON object each, at most 256 KiB per frame.
- **Request and response**: every frame the worker sends carries an `id` of its
  choice; the server's answer carries the same `id`. Requests may be
  pipelined: answers can arrive out of order.
- **Unsolicited frames**: the server also sends frames without an `id`
  (`jobs-available`, `tasks-available`, `upload-request`, `trace-request`,
  `upgrade`, `rotate-key-request`). They need no answer.
- **Scope**: an organization's worker belongs to one private region. It can
  only claim that region's jobs and write their results. It cannot read checks,
  configuration or any other data of the organization.
- **Trust**: the server treats everything a worker sends as untrusted input.

### Compatibility rules for a worker

The protocol grows by adding optional fields and frame types, without bumping
its version. To stay compatible with future servers:

- **Ignore unknown fields and unknown server frame types.**
- **Never send a frame type the server did not announce.** The server closes
  the connection with code `4400` on a frame type it does not know. Only send
  `set-parameter` when the identity `hello` lists the parameter, and only send
  `rotate-key` to a server whose `hello` carries `sealingFingerprints`.
- Omit what you do not implement: every field but `type` is optional on the wire.

## Connection and authentication

A worker has two keys, generated on its own machine. Only the public halves
ever reach the server.

| Key | Kind | Used for | Sent as |
|---|---|---|---|
| Signing key | Ed25519 | Signing reconnects and HTTP calls | `ed25519PublicKey`: base64 (standard) of the 32 raw bytes |
| Sealing key | [age](https://age-encryption.org) hybrid ML-KEM-768 + X25519 | Opening the secrets sealed to the worker | `x25519PublicKey`: the age recipient, `age1pq1…` |

The field is still named `x25519PublicKey` for history. Since `0.62.0` a new
enrollment must send a hybrid (post-quantum) key: a classic `age1…` X25519 key
is refused with `SEALING_KEY_CLASSIC`. With the age CLI 1.3 or later,
`age-keygen -pq` generates one and `age-keygen -y` prints its recipient.

### First connection: enrollment

An organization admin mints a one-shot enrollment token (`spe_…`) for a
private region (dashboard, or `POST /api/v1/orgs/{org}/agent-enrollment-tokens`
with `{"regionSlug": "lab"}`). The worker opens the socket with it as a bearer
token:

```http
GET /api/v1/agent/ws HTTP/1.1
Authorization: Bearer spe_3f9c…
```

- An invalid, expired or used token is answered `401` before the upgrade.
- After the upgrade the server sends a `hello` without identity, then waits 30
  seconds for the `enroll` frame.
- On success it answers `enrolled`, then sends the identity `hello`.
- On refusal it answers `error` (same `id` as the `enroll`) and closes with code `4401`.
  The token is consumed only on success, so a refused enrollment can be retried
  with the same token.

```mermaid
sequenceDiagram
    participant W as Worker
    participant S as Server
    W->>S: GET /api/v1/agent/ws (Authorization: Bearer spe_…)
    S-->>W: 101 Switching Protocols
    S->>W: hello {protocol, serverTime, serverVersion, minAgentVersion, sealingKinds}
    W->>S: enroll {id, name, ed25519PublicKey, x25519PublicKey, bootId, version, autoUpgrade}
    Note over S: checks the keys, the region, the quota,<br/>consumes the token, creates the agent
    S->>W: enrolled {id, agentUid, workerUid, region, fingerprint}
    S->>W: hello {agentUid, workerUid, region, acceptsDescription, parameters, sealingFingerprints, …}
    W->>S: describe {software, version, checkTypes, capabilities}
    Note over W: save agentUid with both private keys
```

Enrollment refusals (`error` frame `code`):

| Code | Cause |
|---|---|
| `SEALING_KEY_CLASSIC` | `x25519PublicKey` is a classic X25519 key. Generate a hybrid one. |
| `VALIDATION_ERROR` | The sealing key is already used by another agent or is a region key of the organization (generate a new identity), or the token's region is invalid. |
| `QUOTA_EXCEEDED` | The organization reached its number of agents (`maxDeportedAgents`). |

A malformed `ed25519PublicKey` or a first frame other than `enroll` closes the
socket with code `4401` and no frame.

### First connection of a device: a setup code or a device code

Since v0.78. A small board is set up from a phone. It is given a setup code,
`<server URL>#<enrollment token>`, or it shows a device code that an admin
approves in the dashboard (**Register an agent**).

1. The device generates an Ed25519 key. Its code is the first 60 bits of the
   SHA-256 of the base64 public key, in Crockford's base32, as `XXXX-XXXX-XXXX`.
2. It calls `POST /api/v1/agent/enroll-device` every 5 seconds, and less often
   once it was refused for some minutes, with
   `{"ed25519PublicKey", "name"}` and the fields of [`describe`](#describe)
   (`device`, `software`, `version`, `checkTypes`, `capabilities`), signed like a
   reconnect (below) over the exact body, without `X-Sp-Agent-Uid`. With a setup
   code, it adds the token as `enrollmentToken` and is approved at once. A token
   that is expired, used or unknown is ignored.
3. `202` with `"status": "pending"`: not approved yet. `200` with
   `"status": "approved"`: the body carries the `agentUid` to keep. `402`: the
   organization reached its number of agents. `403`: the agent was revoked.
4. It opens the WebSocket with signed headers and sends `describe`. It never
   sends `enroll`.

### Every later connection: signed headers

The worker keeps its `agentUid` and both private keys. Every reconnect signs
the request instead of presenting a token:

```http
GET /api/v1/agent/ws HTTP/1.1
X-Sp-Agent-Uid: 0d7f2c1e-…
X-Sp-Timestamp: 2026-12-12T19:32:00Z
X-Sp-Nonce: 9f2c4e1a7b3d5e60
X-Sp-Signature: <base64 Ed25519 signature>
X-Sp-Signature-Version: 2
X-Sp-Agent-Boot-Id: 6a1f…
```

The signature covers this exact string (the v2 challenge):

```text
v2|GET|/api/v1/agent/ws|<X-Sp-Timestamp>|<X-Sp-Nonce>|<hex SHA-256 of the body>
```

A reconnect has no body, so the last part is the SHA-256 of the empty string,
`e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855`. The path is
the request URI the server receives (path and query). `X-Sp-Timestamp` is
RFC 3339 in UTC and must be within 5 minutes of the server's clock. The nonce
is any random string, and is accepted once. An absent
`X-Sp-Signature-Version` selects the legacy v1 challenge
(`GET|/api/v1/agent/ws|timestamp|nonce`), kept only for old agents: always send
`2`.

| Answer | Cause |
|---|---|
| `401` | Missing headers, unknown agent, timestamp out of the window, nonce already used, bad signature. |
| `403` | The agent was deleted (revoked). Terminal: enroll again with a new token. |
| `503` with `Retry-After` | The server could not check the credentials (database blip). Retry. |

After the upgrade the server sends the identity `hello` and the connection is
ready.

```mermaid
sequenceDiagram
    participant W as Worker
    participant S as Server
    W->>S: GET /api/v1/agent/ws (X-Sp-Agent-Uid, X-Sp-Timestamp, X-Sp-Nonce, X-Sp-Signature, X-Sp-Signature-Version: 2, X-Sp-Agent-Boot-Id)
    Note over S: checks the agent, the clock skew,<br/>the nonce, the signature
    S-->>W: 101 Switching Protocols
    Note over S: frees the previous process's leases<br/>if the boot ID changed
    S->>W: hello {agentUid, workerUid, region, acceptsDescription, parameters, …}
    W->>S: describe {software, version, checkTypes, capabilities}
    W->>S: claim {id, maxJobs, autoUpgrade}
```

### The boot ID

`bootId` (on `enroll`) and the `X-Sp-Agent-Boot-Id` header (on reconnect) carry
a random value the worker generates once per process start. When it changes,
the server frees the job leases the previous process held, so the new process
can run those checks at once instead of waiting for the leases to expire. A
reconnect from the same process keeps the same value and keeps its in-flight
leases. Optional: without it, leases simply expire.

### Keepalive and liveness

- The server sends WebSocket ping control frames every 25 seconds by default.
  Answer them with pongs (WebSocket libraries do it for you). Any frame, ping or
  pong counts as proof of life; two probe cycles of complete silence close the
  connection.
- The worker may ping the server too. A failed ping means a half-open link:
  reconnect.
- The region shows the agent offline after 5 minutes without news.
- An idle worker may stretch the cadence with the `maxIdleSeconds` connection
  parameter (see [`set-parameter`](#set-parameter)).

### Close codes

| Code | Meaning | What to do |
|---|---|---|
| `4400` | Malformed or unknown frame type | Fix the worker; reconnect. |
| `4401` | Enrollment failed | Read the `error` frame sent before it. |
| `4403` | The agent was revoked during the connection | Stop. Enroll again with a new token. |
| `1001` | The server is shutting down | Reconnect with backoff. |
| `1011` | Internal error | Reconnect with backoff. |

Reconnect with an exponential backoff (the standard agent starts at 5 seconds
and caps at 60).

## Frames

All frames are JSON objects with a `type`. Fields not relevant to a frame are
omitted. Timestamps are RFC 3339 strings. Durations named `period` are Go
duration strings (`"1m0s"`, `"30s"`).

### Worker to server

| Type | Purpose | Answered by |
|---|---|---|
| `enroll` | Register the keys (first connection only, first frame) | `enrolled` or `error` |
| `describe` | Say what the worker is (first frame of every connection) | nothing, or `error` |
| `claim` | Ask for due jobs; also the worker's heartbeat | `jobs` or `error` |
| `result` | Report the outcome of one job | `ack` or `error` |
| `set-parameter` | Tune the connection | `parameter` or `error` |
| `rotate-key` | Replace the sealing key | `rotate-key-challenge`, `ack` or `error` |
| `rotate-key-proof` | Prove possession of both keys | `ack` or `error` |

#### `enroll`

```json
{
  "type": "enroll",
  "id": "1",
  "name": "lab-worker-1",
  "ed25519PublicKey": "q2o5…=",
  "x25519PublicKey": "age1pq1…",
  "bootId": "6a1f…",
  "version": "0.62.0",
  "autoUpgrade": false,
  "runtime": "binary",
  "system": {"os": "linux", "arch": "amd64", "kernel": "6.8.0", "osName": "Debian 13", "cpus": 4}
}
```

| Field | |
|---|---|
| `name` | Display name of the agent (default `agent`). Admins can rename it later. |
| `ed25519PublicKey`, `x25519PublicKey` | The two public keys (see above). |
| `bootId` | Per-process random ID. |
| `version` | See [Versioning](#versioning-and-compatibility). |
| `autoUpgrade` | `false`: the worker ignores `upgrade` frames, so the server never sends any. A custom worker sends `false`. |
| `runtime` | Where it runs: `kubernetes`, `docker`, `podman` or `binary`. Display only. |
| `selfUpdated`, `imageVersion` | Only for the standard agent's self-update. Omit. |
| `system` | Host description shown in the dashboard: `os`, `arch`, `kernel`, `osName`, `cpus`, and `wrapper` (`{"name", "version"}`) for an app that wraps the worker. Display only. |

#### `describe`

Since v0.78. What the worker is: its device, its software and what it can run.
Send it as soon as the identity `hello` arrives, on every connection, when that
`hello` carries `acceptsDescription: true`. Send it again when something in it
changes.

```json
{
  "type": "describe",
  "device": "Raspberry Pi 5",
  "software": "acme-worker",
  "version": "1.4.0",
  "checkTypes": ["http", "tcp"],
  "capabilities": ["ipv4", "stored-credentials"]
}
```

| Field | |
|---|---|
| `software` | Required. The program: `solidping` for the standard agent, a name of your own for a custom worker. |
| `version` | The version of `software`. It is compared with the server's only for `solidping`: any other program has its own versions, and is never shown as outdated. |
| `device` | The hardware model, at most 64 characters. Display only, separate from the agent's name. Omit it when there is nothing to say. |
| `checkTypes` | Required. The [check types](#check-types-config-and-results) it runs, with their API names (`freebox_line`) and plugin types (`x-…`) included. **It never receives a job of another type**, and no job at all with `[]`. |
| `capabilities` | Required. What it can do on top of its checks. See [Capabilities](#capabilities). |
| `autoUpgrade`, `runtime`, `system`, `pool`, `plugins` | Optional, as on `enroll` and `claim`. |

Both lists are closed: a name that is missing is something the worker cannot do.
The server stores the description, shows it in the dashboard, and uses it until
the next one. An invalid one gets an `error` with the code `VALIDATION_ERROR` and
changes nothing. An agent that never sent any is taken for a standard agent older
than v0.78, which reports itself in its claims.

#### `claim`

```json
{
  "type": "claim",
  "id": "2",
  "maxJobs": 5,
  "capabilities": ["ipv4", "ipv6", "icmp", "check-type-tcp", "check-type-http"],
  "version": "0.62.0",
  "autoUpgrade": false
}
```

| Field | |
|---|---|
| `maxJobs` | Jobs wanted, 1 to 32 (default 5). The server may return fewer, or none. |
| `maxSlowJobs` | Optional cap on the slow-lane jobs of this claim: the free runners left to slow checks once the fast-lane reserve and the slow checks running are set aside. The server claims slow jobs first up to it, then fast jobs in the rest of `maxJobs`, as for a server's own worker. `0` means no slow job now. Without it, slow and fast jobs come mixed, uncapped. |
| `checkUid` | Optional: claim only this check's job (the standard agent uses it for "Run now"). |
| `capabilities` | Only against a server older than v0.78. See [Before `describe`](#before-describe). |
| `version`, `autoUpgrade`, `runtime`, `system` | As on `enroll`. |
| `plugins` | Manifests of the plugin check types (`x-…`) the worker runs, sent on the first claim of a connection: `type`, `plugin`, `version`, `protocol`, `description`, `labels`, `minPeriod`, `defaultPeriod`, `maxPeriod` and the config JSON `schema`. The server stores them so the dashboard can show and validate the form while the worker is offline. See [plugins](/features/plugins). |
| `pool` | The worker's runner pool, sent with `version` (first claim of a connection): `size` (`SP_SERVER_CHECK_WORKER_NB`), `fastLaneReserved` and, when the worker has a memory limit, `maxPoolHint`. The server stores it on the worker row; the daily scheduling review sizes the private location from it. Optional: without it the location's sizing verdict is unknown. |

Every claim refreshes the agent's liveness. An idle worker still claims about
once a minute.

#### `result`

```json
{
  "type": "result",
  "id": "3",
  "jobUid": "a1309e07-5c1b-4b8e-9f6e-2d0c7b9e4f11",
  "status": 3,
  "duration": 12.4,
  "metrics": {"connection_time_ms": 11.9},
  "output": {"host": "10.0.0.5", "port": 5432},
  "execStart": "2026-12-12T19:33:16.002Z"
}
```

| Field | |
|---|---|
| `jobUid` | The `uid` of the job (a canonical UUID). Required. |
| `leaseToken` | The `leaseToken` of the job, unchanged. Without it, a result that arrives after the worker claimed the same job again ends the newer run's claim, and the check can run twice at once. Optional. Since v0.78. |
| `status` | `3` up, `4` down, `5` timeout, `6` error (the worker could not run the check), `7` degraded, `8` warning. |
| `duration` | How long the check took, in **milliseconds** (a number, may be fractional). |
| `metrics` | Numeric values that can be aggregated and charted, keyed by name (`*_ms` for times). |
| `output` | What the result page shows. Put the failure reason in `output.error`. |
| `execStart` | When the probe started, by the worker's clock. Feeds the scheduling delay statistics; optional. |
| `diagnostics` | Optional failure evidence: `failureResponse` (the HTTP response that failed), `screenshot` (a capture marker, see [Captures](#captures-and-traces)), `screenshotError`, and `networkFailure` (`class`, `host`, `address`, `port`: the endpoint a transport failure was dialing, which lets the server ask for a path trace). |
| `configPatch` | Values the run learned and asks the server to store in the check's config. Only some check types accept it; omit it. |

`metrics`, `output` and `configPatch` are limited to 64 KiB each once
serialized. The server answers `ack`:

```json
{"type": "ack", "id": "3", "nextScheduledAt": "2026-12-12T19:33:36.554Z"}
```

`nextScheduledAt` is when the job runs next. The server computes it; a worker
uses it only to know when to claim again.

### Server to worker

| Type | Purpose |
|---|---|
| `hello` | Sent first on every connection (twice on an enrollment) |
| `enrolled` | Answer to `enroll` |
| `jobs` | Answer to `claim` |
| `ack` | Answer to `result`, and to a completed key rotation |
| `error` | Refusal of any frame |
| `parameter` | Answer to `set-parameter` |
| `rotate-key-challenge` | Answer to `rotate-key` |
| `jobs-available` | Unsolicited: a check was created, claim now |
| `tasks-available` | Unsolicited: worker tasks became claimable, claim them now |
| `upload-request` | Unsolicited: upload a capture you hold |
| `trace-request` | Unsolicited: run a path trace and upload it |
| `upgrade` | Unsolicited: restart on the server's version |
| `rotate-key-request` | Unsolicited: an admin asked for a sealing key rotation |

#### `hello`

```json
{
  "type": "hello",
  "protocol": 1,
  "serverTime": "2026-12-12T19:32:00Z",
  "serverVersion": "0.70.0",
  "minAgentVersion": "0.62.0",
  "sealingKinds": ["x25519", "mlkem768x25519"],
  "agentUid": "0d7f2c1e-…",
  "workerUid": "3b8e…",
  "region": "@lab",
  "reportsOnce": true,
  "acceptsDescription": true,
  "signalsTasks": true,
  "parameters": {"maxIdleSeconds": 0},
  "sealingFingerprints": {"current": "4f1c9a0b2d3e5f60"}
}
```

| Field | |
|---|---|
| `protocol` | The protocol version, `1`. A worker that does not know the announced version disconnects. |
| `serverTime`, `serverVersion` | Informational. |
| `minAgentVersion` | Below this version the server flags the agent "Outdated" (notification only). |
| `sealingKinds` | Sealing key kinds the server seals to. `mlkem768x25519` is required by this page. |
| `agentUid`, `workerUid`, `region` | Identity (absent from the first `hello` of an enrollment). `region` is the private region, prefixed `@`. |
| `noWorkerTasks` | `true` for a platform agent: it never polls worker tasks. Not relevant to an organization worker. |
| `signalsTasks` | The server sends `tasks-available` when worker tasks become claimable: claim worker tasks only after one, never on a timer. Absent from older servers: poll the task claim route instead. |
| `reportsOnce` | The server keeps the capability set and version per connection. For servers without `acceptsDescription`: see [Before `describe`](#before-describe). |
| `acceptsDescription` | Since v0.78. The server knows [`describe`](#describe): send it now. |
| `parameters` | Connection parameters the server accepts, with their stored value. |
| `sealingFingerprints` | The worker's sealing key fingerprints as the server holds them: `current`, `previous` (while sealed data still lists it), `next` (a hybrid key waiting for its region to switch). |

#### `enrolled`

`agentUid` (save it), `workerUid`, `region` and `fingerprint` (a short
fingerprint of the signing key, shown in the dashboard).

#### `jobs`

```json
{
  "type": "jobs",
  "id": "2",
  "jobs": [
    {
      "uid": "a1309e07-5c1b-4b8e-9f6e-2d0c7b9e4f11",
      "checkUid": "2a89004d-f151-46d8-a2cd-d04e231e9a5d",
      "type": "tcp",
      "config": {"host": "10.0.0.5", "port": 5432, "timeout": "10s"},
      "region": "@lab",
      "period": "20s",
      "scheduledAt": "2026-12-12T19:33:16.554Z",
      "costEwmaMs": 11.2,
      "checkPeriod": "20s",
      "checkRegions": ["@lab"]
    }
  ],
  "retryInMs": 19400
}
```

| Job field | |
|---|---|
| `uid` | The job, to quote in `result.jobUid`. |
| `leaseToken` | Names this claim of the job. Send it back in `result.leaseToken`. Since v0.78. |
| `checkUid` | The check it belongs to. |
| `type` | The check type. See [Check types](#check-types-config-and-results). |
| `config` | The public part of the check's config. |
| `configSealed` | The secret part, sealed to the worker. See [Sealed secrets](#sealed-secrets). |
| `region` | The region the run is for. |
| `period` | The job's period. |
| `scheduledAt` | When to run it. A job can be handed out up to 30 seconds (and at most half its period) early: **wait until `scheduledAt`** before running it. |
| `costEwmaMs`, `lane` | Scheduling statistics: how long the job usually takes, and its lane (`0` fast, `1` slow). Useful to order work. |
| `checkPeriod`, `checkRegions` | The check's own schedule, for workers that keep runs phase-locked. |
| `tunnel`, `tunnelHops` | For a check that reaches its target through SSH or SOCKS5 checks (`tunnelCheckUid` in its config): each hop's `type` (`ssh` or `socks5`), `checkUid`, public `config` and `configSealed`, in dial order. A worker that does not support tunnels reports such a job as an error result. |
| `captureRequestedAt` | An operator clicked "Capture now": take a screenshot even if the run succeeds. Only browser checks. |

`retryInMs`, when present, is how long until the next job of the worker's scope
becomes claimable. Sleep that long (or until `jobs-available`, or until a
result is acknowledged), then claim again. Without it, claim again within a
minute.

#### `error`

```json
{"type": "error", "id": "3", "code": "NOT_FOUND", "title": "job no longer exists"}
```

`id` is the refused frame's `id`. Codes:

| Code | Frames | Meaning |
|---|---|---|
| `VALIDATION_ERROR` | `enroll`, `result` | Invalid input; `title` says which. On a result: missing or malformed `jobUid`, status out of range, negative duration, payload over 64 KiB. |
| `QUOTA_EXCEEDED` | `enroll` | Agent quota reached. |
| `SEALING_KEY_CLASSIC` | `enroll` | Classic sealing key. |
| `FORBIDDEN` | `result` | The job exists but is outside this worker's org or region. |
| `NOT_FOUND` | `result` | The job no longer exists: the check was deleted, disabled or moved to other regions meanwhile. Drop the result. |
| `INTERNAL_ERROR` | `claim`, `result`, rotation | Server-side failure. On a result it also means the lease expired and another worker re-claimed the job: drop the result. |
| `UNKNOWN_PARAMETER`, `INVALID_PARAMETER` | `set-parameter` | See below. |
| `ROTATION_*` | `rotate-key`, `rotate-key-proof` | See [Key rotation](#sealing-key-rotation). |

An `error` never closes the connection by itself.

#### `jobs-available`

`{"type": "jobs-available"}`. A check was created somewhere: claim now instead
of waiting for the next poll. It is a hint only, and it may concern a check
the worker cannot claim (the claim then returns no jobs).

The check fetcher alone reacts to it: worker tasks have their own signal,
`tasks-available`.

#### `tasks-available`

`{"type": "tasks-available", "kinds": ["discovery"]}`. Worker tasks of these
kinds became claimable for the worker's organization and region (`kinds`
absent or empty: any kind). The server sends it when a task is created, when a
slice is released or stepped back to pending, when a crawl becomes due, when a
failed slice's retry delay or a dead worker's lease runs out, right after the
identity `hello` when something is already claimable, and to every worker
after its own event bus reconnected (events may have been lost).

A worker whose `hello` carried `signalsTasks` claims worker tasks
(`POST /api/v1/agent/tasks/claim`) only after this frame, never on a timer:
on a signal it claims the named kinds until a claim answers `204`, runs each
task it gets, and stops. A signal received while every slot is busy is kept
until a slot frees. It is a nudge, never a count: a claim may still answer
`204`. While the WebSocket is down no signal arrives and the worker claims
nothing; the signal sent after the next `hello` restarts the drain.

#### `set-parameter`

```json
{"type": "set-parameter", "id": "7", "name": "maxIdleSeconds", "value": 180}
```

Answered by `{"type": "parameter", "id": "7", "name": "maxIdleSeconds", "value": 180}`
with the value applied. The value is stored on the agent and applies to its
next connections too. The only parameter today is `maxIdleSeconds`: the longest
silence, in seconds, the worker wants on its socket (0: the default 25-second
cadence; clamped to 25 seconds to 30 minutes). With a window set, the server
pings only after that much silence, the worker should claim just inside the
window, and the agent counts as offline after 5 times the window (at least 5
minutes).

#### `upgrade`

`{"type": "upgrade", "targetVersion": "0.70.0"}` asks the standard agent to
finish its jobs and exit, so its supervisor restarts it on the new image. It is
only sent to a worker that announced `autoUpgrade: true`. A custom worker
announces `false` and never receives it.

## Capabilities

`capabilities` is a list of lowercase `[a-z0-9-]` names, without duplicates.

| Name | Meaning | Effect |
|---|---|---|
| `ipv4`, `ipv6` | The worker can reach the internet over that family. | Hint for the region picker and the check form. |
| `icmp` | The worker can send pings. | Without it, `icmp` jobs are never handed out. |
| `browser` | The worker can run `browser` checks (a Chrome is reachable). | Form warning only. |
| `stored-credentials` | The worker holds a sealing key. | Without it, a check with stored credentials is never handed out. |
| `discovery`, `crawl`, `check-discovery` | Worker tasks (network scans, crawls, listings of checks with discovery on) the worker runs. | Not covered here: they use separate signed HTTP routes. |
| `rotate-key` | The worker can rotate its sealing key on request. | Enables the admin's "Rotate sealing key" action. |
| `region-key-<fingerprint>` | The worker holds the region's shared sealing key with that fingerprint. | Jobs sealed to the region key are handed out. |

### Before `describe`

A server older than v0.78 does not send `acceptsDescription`, and closes the
connection on a `describe` frame. It reads `capabilities` and `version` on the
claims instead. There, the check types are capabilities too: `check-type-<type>`
(`_` becomes `-`: `check-type-freebox-line`) and the plugin types as they are.

When the `hello` carries `reportsOnce: true`, send both on the first claim, then
`capabilities` again only when they change. Otherwise send both on every claim.
A worker that reports no `check-type-*` there is treated as an agent older than
`0.56.0` and handed every type those agents ran (`http`, `tcp`, `icmp`, `dns`,
`ssl`, `smtp` and more). `stored-credentials` is not used there.

Newer servers still accept this from an agent that never sent `describe`.

Passive types (`heartbeat`, `email`, `private-location`) never reach a worker:
the server evaluates them itself.

## Check types: config and results

A job's `config` is the check's config, as the API returns it in
`GET /api/v1/orgs/{org}/checks/{uid}`, without its secret fields (those come
sealed, see below). Its shape per type is published as JSON Schemas:

- `GET /api/v1/checks/schema` lists every type's schema;
  `GET /api/v1/checks/schema/{type}` returns one (for example
  [`tcp`](https://github.com/solidping/solidping/blob/main/server/internal/checkers/schemas/tcp.json)).
- The [check types](/features/check-types) page describes every type and its options.
- Durations in a config (`timeout`, …) are Go duration strings.
- A key you do not know: ignore it, unless it changes the target. A worker must
  never run a check it does not fully understand: report an error result
  instead.

For the result, `status`, `duration` and `output.error` are what the dashboard
needs. To make your results look like the built-in checker's (same charts, same
result page), use the metric and output names of the matching checker, in
`server/internal/checkers/check<type>/`. For `tcp`: metrics
`connection_time_ms`, `tls_handshake_time_ms`, `total_time_ms`; output `host`,
`port`, `tls_enabled`.

The status values are those of `result.status`: report `4` (down) when the
target answered wrong or did not answer, `5` when your own timeout fired, and
`6` only when the worker could not run the check at all (unsupported option,
unreadable secret).

## Sealed secrets

Secrets of a check that runs only in private regions (passwords, tokens,
private keys) are never sent in clear. They are sealed with
[age](https://age-encryption.org) to the public sealing keys of the region's
agents, often in the user's browser, and the server cannot open them.

`configSealed` is a JSON string:

```json
{"v": 2, "alg": "age-mlkem768x25519", "fingerprints": ["4f1c9a0b2d3e5f60"], "ct": "<base64>", "origin": "browser"}
```

- `ct` is the base64 (standard) of a binary age file. Decrypt it with your
  sealing identity (`age -d -i identity.txt`). `alg` is `age-mlkem768x25519`
  for hybrid keys, `age-x25519` for blobs sealed to old classic keys.
- `fingerprints` are the first 8 bytes, in hex, of the SHA-256 of each
  recipient string the blob was sealed to.
- The plaintext is a JSON object of secret fields. Merge it over `config`
  (secret keys win) and run the check with the result. Keep the plaintext in
  memory only.
- A blob that does not open with your key: report an error result ("sealed
  credentials not addressed to this agent"). Never run the check without them.

**Target binding.** A plaintext sealed by a browser carries a reserved
`_binding` object: `{"type": "<check type>", "digest": "<hex SHA-256>"}`. The
digest covers the check's target fields in the public `config` (host, URL,
port, …), so whoever can edit the stored config cannot point the sealed
password at another host. Before using the secrets, a worker should recompute
the digest from the job's `config` and refuse the job when it differs, or when
the plaintext carries a key that is not a secret field of the type. The
canonical form and the target fields of each type are defined in
`server/internal/crypto/credentials/binding.go`, with a shared test fixture in
`web/dash0/src/lib/__fixtures__/target-binding.json`. Drop `_binding` before
merging.

### Sealing key rotation

Optional. A worker that reports the `rotate-key` capability can replace its
sealing key without re-enrolling:

```mermaid
sequenceDiagram
    participant W as Worker
    participant S as Server
    S-->>W: rotate-key-request (optional: an admin asked)
    W->>S: rotate-key {id, newSealingPublicKey}
    S->>W: rotate-key-challenge {id, currentChallenge, newChallenge}
    Note over W: open each challenge with the matching key
    W->>S: rotate-key-proof {id, currentAnswer, newAnswer}
    S->>W: ack {id, sealingFingerprints}
    Note over W: keep the old identity until no<br/>sealingFingerprints names it
```

- `rotate-key` carries `newSealingPublicKey`, the new age recipient.
- `rotate-key-challenge` carries `currentChallenge` (sealed to the current
  key) and `newChallenge` (sealed to the new one); `rotate-key-proof` answers
  with `currentAnswer` and `newAnswer`.
- Each challenge is a sealed envelope (same format as `configSealed`) whose
  plaintext is `{"challenge": "<hex>"}`; the answer is that hex string. The
  proof must arrive within 60 seconds.
- `ack` without a challenge means the new key already is the current one.
- The server then re-seals the region's secrets to the new key in the
  background; until `previous` disappears from `sealingFingerprints`, keep
  both identities and try both when opening a blob.

| Code | Meaning |
|---|---|
| `ROTATION_INVALID_KEY` | Not an age recipient of a supported kind. |
| `ROTATION_WEAKER_KEY` | Weaker than the current key (classic after hybrid). |
| `ROTATION_DUPLICATE_KEY` | Used by another agent, a region key, or a key this agent already had. |
| `ROTATION_IN_PROGRESS` | The previous rotation's re-sealing has not finished. |
| `ROTATION_NO_CHALLENGE` | Proof without a pending challenge, or after 60 seconds. |
| `ROTATION_INVALID_PROOF` | The answers do not open both challenges. |
| `ROTATION_CONFLICT` | The key changed meanwhile: send `rotate-key` again. |

## Captures and traces

Optional, and best-effort on both sides. The socket is JSON only, so binary
evidence goes through `POST /api/v1/agent/attachments`, signed like a
reconnect (v2 challenge, with the SHA-256 of the body and the full request URI
including `?topic=`).

- **Screenshots**: a result carries a marker
  `diagnostics.screenshot = {"available": true, "captureId": "<your id>", "format": "png", "capturedAt": "…", "onDemand": false}`
  and keeps the bytes in memory. If that result opens an incident, the server
  sends `{"type": "upload-request", "captureId": "<your id>", "topic": "incidents/<uid>/screenshot"}`,
  and the worker posts the bytes to `/api/v1/agent/attachments?topic=<topic>`.
  Always use the `topic` the server sent.
- **Path traces**: a result whose `diagnostics.networkFailure` names the
  endpoint that failed may get a `trace-request` with
  a `trace` object (`host`, `address`, `port`, `rounds`, `maxHops`, `budgetMs`)
  and a `topic`. The worker traces the route to `address` and uploads the result.

A worker that implements neither omits `diagnostics` and ignores both frames.
The attachment route is documented in the
[wiki](https://github.com/solidping/solidping/blob/main/wiki/api-specification/agents.md).

## The claim loop

```mermaid
sequenceDiagram
    participant W as Worker
    participant S as Server
    W->>S: claim {id: "2", maxJobs: 5}
    S->>W: jobs {id: "2", jobs: [A, B], retryInMs}
    Note over W: wait for each job's scheduledAt, run it
    W->>S: result {id: "3", jobUid: A, status: 3, duration, metrics, output}
    S->>W: ack {id: "3", nextScheduledAt}
    W->>S: result {id: "4", jobUid: B, status: 4, …}
    S->>W: ack {id: "4", nextScheduledAt}
    W->>S: claim {id: "5", maxJobs: 5}
    S->>W: jobs {id: "5", jobs: [], retryInMs: 19400}
    S-->>W: jobs-available
    W->>S: claim {id: "6", maxJobs: 5}
    S-->>W: tasks-available {kinds: ["crawl"]}
    W->>S: POST /api/v1/agent/tasks/claim {kinds: ["crawl"]} (HTTP)
```

1. Claim. Run every returned job at its `scheduledAt`, concurrently if you can.
2. Send one `result` per job, then claim again.
3. When a claim returns nothing, sleep `retryInMs` (at most a minute), and wake
   up early on `jobs-available`.
4. Worker tasks (crawls, check listings) are claimed over signed HTTP, and
   only after a `tasks-available` frame (see above).

### Leases

- Claiming a job leases it to the worker until `scheduledAt` + the longest of
  its period and its timeout + 30 seconds. Nobody else runs it meanwhile.
- The result releases the lease and schedules the next run. The server
  computes the next `scheduledAt` from the check's period, phase-locked.
- A worker that disconnects keeps its leases until they expire. A restarted
  process (new boot ID) gets them freed at reconnect.
- A result that arrives after the lease expired and the job was re-claimed is
  refused (`INTERNAL_ERROR`): drop it.
- The organization's checks-per-minute allowance is enforced at claim time: a
  job over it is skipped to its next period and never reaches the worker.

## Versioning and compatibility

| Constant | Value | Meaning |
|---|---|---|
| `protocol` (in `hello`) | `1` | Bumped only on a breaking change. The server never refuses a worker for its version otherwise. |
| `MinSupportedAgentVersion` | `0.41.0` | Below it, the dashboard shows the agent as "Unsupported" (the server still serves it). |
| `MinAgentVersion` | `0.62.0` | Below it, the agent is "Outdated": the dashboard flags it and the org's admins get an email. |

**What a custom worker announces as `version`.** Its own version, next to a
`software` of its own in [`describe`](#describe): the server then never compares
it with SolidPing's. Against a server older than v0.78, announce the SolidPing
release whose protocol it implements (`0.62.0` or later), because an empty or
older version counts as outdated there. With `autoUpgrade: false`, the server
never asks the worker to restart.

The server stays compatible with any agent released at least a month ago, and
aims for six months: an optional field a worker relies on is not removed
before then. See the
[compatibility rule](https://github.com/solidping/solidping/blob/main/wiki/conventions/agent-compatibility.md).

## Checklist

A worker that does the following works with today's server:

- [ ] Generates an Ed25519 key and a hybrid age key, and keeps both private
      halves in a file only its user can read.
- [ ] Enrolls once with a `spe_` token, and saves `agentUid`.
- [ ] Reconnects with v2 signed headers, a fresh nonce, and a boot ID per process.
- [ ] Answers WebSocket pings, and reconnects with backoff.
- [ ] Sends `describe` first on every connection, with exactly the `checkTypes` it
      runs, and `autoUpgrade: false`.
- [ ] Waits for `scheduledAt`, sends one `result` per job with `duration` in milliseconds.
- [ ] Reports an error result for a job it cannot run, instead of skipping it.
- [ ] Ignores unknown frames and fields, and never sends a frame the server did not announce.
