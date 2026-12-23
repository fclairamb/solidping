# Agents & Private Locations

Deported agents connect outbound over a WebSocket and execute checks from a
private region (a customer network, a branch office, a lab). This page is the
route surface only — the enrollment protocol, the Ed25519 key ceremony, the
threat model, and the operational guidance live in
[`../features/deported-agents.md`](../features/deported-agents.md).
The frame-by-frame WebSocket protocol, for third-party workers, is the public
docs page `web/docs/docs/internal/agent-websocket-protocol.md`; the frame JSON Schemas are
generated in `server/internal/agents/schema/` (`TestProtocolSchemas`), and
`TestProtocolDocCoversFrames` fails when a frame field is missing from the page.

## Agent transport

### GET /api/v1/agent/ws
The agent's long-lived control channel: job dispatch down, results and
heartbeats up. Registered outside the normal user-auth chain — agents are not
users.

Auth (agent credentials, two phases):
- **First connect**: a one-shot enrollment token presented as a bearer token.
  These tokens are prefixed `spe_` and are consumed on use — the agent
  registers its Ed25519 public key during this connect.
- **Every reconnect afterwards**: Ed25519 request signing, with the headers
  `X-Sp-Agent-Uid`, `X-Sp-Timestamp`, `X-Sp-Nonce`, and `X-Sp-Signature`. The
  timestamp bounds replay windows and the nonce makes each signature
  single-use.
- Both phases carry the agent's per-process boot ID (`bootId` in the enroll
  frame, `X-Sp-Agent-Boot-Id` on reconnect, optional). A changed boot ID frees
  the leases of the agent's previous process (spec 2026-11-14-03).

### POST /api/v1/agent/enroll-device
Enrollment of a device: a board (ESP32) set up from a phone. Either it was given
a setup code (`<server URL>#spe_...`) and sends its token as `enrollmentToken`,
or it shows the code of its Ed25519 key (`agents.DeviceCode`, 12 characters, 60
bits), an admin approves the code with the `deviceCode` of an enrollment token,
and the device calls this route every few seconds until then. Not in
`openapi.yaml`: only firmware calls it.

Body `{"ed25519PublicKey", "name", "device", "software", "version", "checkTypes", "capabilities", "enrollmentToken"}` (the last one optional), signed with that key: headers
`X-Sp-Timestamp`, `X-Sp-Nonce`, `X-Sp-Signature`, `X-Sp-Signature-Version: 2`.

| Response | Meaning |
|---|---|
| `202 {"status":"pending","deviceCode"}` | Not approved (or the approval expired). Nothing is stored. |
| `200 {"status":"approved","deviceCode","agentUid","region"}` | Enrolled. The same key always gets the same agent. |
| `400` | Malformed body or description |
| `401` | Bad signature, or a clock more than 5 minutes off |
| `402 QUOTA_EXCEEDED` | `maxDeportedAgents` reached. The approval stays usable. |
| `403` | The agent was revoked |

A usable `enrollmentToken` for another location, or sent by a revoked device,
replaces the agent of the key. An invalid, expired or used one is ignored: the
answer is what it would be without it.

The description (`models.AgentDescription`) is stored in `agents.description` at
every approved call, with the version, as for a `describe` frame. The device then
connects to `/agent/ws` with signed headers. `GET /agents` returns it as
`description`, `null` for an agent that never sent one.

### POST /api/v1/agent/attachments
The WS route's sibling, and its counterpart: the socket is a JSON control
channel, this is the only way an agent gets **binary bytes** into storage
(spec 2026-08-21-01). Agents hold no object-storage credentials by design, so
the server writes the blob on their behalf.

Auth: the **same** Ed25519 signed headers as a WS reconnect
(`X-Sp-Agent-Uid` / `X-Sp-Timestamp` / `X-Sp-Nonce` / `X-Sp-Signature`, ±5 min
skew, cluster-wide replay guard). No bearer token, no second credential.

Request: raw body (`image/png` today, **sniffed** from the magic bytes rather
than believed from a header), with the attachment key in `?topic=`. The topic is
`<entity>/<uid>/<kind>`, e.g.
`incidents/9a1eb273-0a95-4d6b-b967-9af076c1f8e8/screenshot`. Per-file size cap
and a rate limit apply; the limit (20/min) is per agent **and per topic entity**,
so check-scoped uploads can never spend the budget an incident's onset upload
needs (spec 2026-09-25-34).

**Authorization never trusts the topic.** A prefix→authorizer registry resolves
the topic's entity; the `incidents/` authorizer requires the incident to exist,
derives the ORGANIZATION FROM THE INCIDENT ROW (never from the request), refuses
an org agent whose org is not the incident's, and refuses an agent whose region
does not serve the incident's check. The `checks/` authorizer (spec
2026-09-25-34) applies the same chain to the check the topic names (live check,
org from the check row, same-org agent, serving region). An unregistered entity
fails closed.

The stored details bag gets the region from the agent's enrolled row and the
`checkUid` from the server's own data (the topic for `checks/`, the incident row
for `incidents/`), which is what makes agent uploads show up on the check's
screenshot listing. A `checks/<uid>/screenshot` upload appends and keeps the
check's last 5; every other topic is replace-on-write.

Responses: `201 {"fileUid": "…"}`; `401` for any authentication failure
(deliberately indistinguishable — no agent-existence oracle); `403` for a topic
the caller may not write under (also deliberately unspecific); `400` malformed
topic or empty body; `413` over the cap; `415` mime mismatch.

### POST /api/v1/agent/tasks/*
Worker tasks (spec 2026-10-22-02): multi-slice work an org agent pulls over
signed HTTP, never over the WebSocket. Same signed headers as the upload above.
Not in `openapi.yaml`, like `/agent/attachments`.

| Route | Body | Responses |
|---|---|---|
| `claim` | `{"kinds": [...]}` (unknown kinds ignored) | `200` claim, `204` nothing to do |
| `:uid/heartbeat` | none | `200 {"leaseUntil"}`, `410` |
| `:uid/step` | `{"state": {...}, "progress": {...}, "units": n}` | `200`, `410`, `413` |
| `:uid/finish` | the kind's result | `200`, `410`, `413` |
| `:uid/fail` | `{"errorCode": "..."}` | `200`, `410` |

- `401` bad signature or revoked agent; `403` system agent (cloud workers cover cloud regions).
- The WS identity `hello` tells a system agent `"noWorkerTasks": true`, so it never starts its task loop and never sees that `403`. An old server omits the field, and the loop runs.
- Bodies are capped at 1 MiB (`413`). An agent holds 1 task at a time.
- `410`: the task is not held by this agent (another holder, lease expired, cancelled, ended). The agent stops `Run`.
- An old server answers `404`: the agent sleeps 15 s and claims again.
- Task kinds are `discovery` (a LAN scan chunk, spec 2026-10-22-04), `crawl` (spec 2026-10-22-03) and `check_discovery` (the listing of a check with discovery on, spec 2026-12-19-02; capability `check-discovery`). An agent reports them as capabilities (`discovery` only when `SP_AGENT_DISCOVERY_ENABLED=true`, `check-discovery` unless `SP_AGENT_CHECK_DISCOVERY_ENABLED=false`) and `GET /orgs/:org/regions` surfaces them in the region's `capabilities` map (`yes`/`no`/`unknown`, hint only). A system agent's report never counts: the server strips the task capabilities.
- The claim carries the server-held state of the previous slice; `step` sends the next one. Lease 2 min, heartbeat every 30 s. Mechanism: `server/internal/workertasks`.

**What triggers an upload.** An agent does not POST here spontaneously. It is
asked, over the WebSocket, by the `upload-request` server frame (spec
2026-08-21-05):

```json
{"type": "upload-request", "captureId": "9f2c…", "topic": "incidents/<uid>/screenshot"}
```

Unsolicited and uncorrelated (no `id`, no response frame), so an agent that
predates it ignores it. For an incident topic it is emitted **only** when a
result carrying a capture marker opens or reopens an incident — never per
failing result — and its `topic` is always generated from the incident row the
server just wrote, never echoed from anything the agent sent. Since spec
2026-09-25-34 a marker that no incident took (a failing run that opened
nothing, or an `onDemand` "Capture now" marker on any run) asks for the upload
under `checks/<uid>/screenshot`, built from the check the server is processing.
The job frame carries `captureRequestedAt` for a "Capture now" run; the agent
forces the capture and marks it `onDemand`. The server honors `onDemand` only
when the job's row says its lease carried a request (`capture_claimed_at`);
otherwise the marker is dropped before the incident pipeline sees the result. `captureId` IS echoed from the agent's marker,
which is safe because it names a slot in that agent's own memory.

Best-effort in both directions: no live connection, an evicted capture, or a
failed POST all mean "no screenshot on that incident". Nothing is queued and
nothing is retried.

## Private regions

A private region is the location label that agents attach to and that checks
target. Auth: org **admin**.

### GET /api/v1/orgs/:org/private-regions
List the org's private regions.

### POST /api/v1/orgs/:org/private-regions
Create a private region.

### PATCH /api/v1/orgs/:org/private-regions/:slug
Change a private region's `name` (1 to 100 characters, trimmed) and/or `emoji`
(at most 16 characters, empty resets it to 🏠). An omitted field is left
unchanged. The slug cannot change: agents, tokens, region keys and checks
reference it. The liveness monitor is renamed with the region, unless its
name was edited by hand. Returns the region row, as in the list.

### DELETE /api/v1/orgs/:org/private-regions/:slug
Delete a private region. Note the path parameter is the region **slug**, not a
uid.

## Enrollment tokens

One-shot `spe_` tokens that let a new agent register itself. Auth: org
**admin**.

### GET /api/v1/orgs/:org/agent-enrollment-tokens
List outstanding enrollment tokens (the secret itself is only returned once, at
mint time).

### POST /api/v1/orgs/:org/agent-enrollment-tokens
Mint an enrollment token. The response carries the plaintext token — this is
the only time it is available.

With `deviceCode` (as typed: any case, dashes optional), no token is minted
(`token` is empty): the device that shows this code may enroll. `400` for a
malformed code, `409 CONFLICT` when the device is already added, revoked, or
approved in another organization.

A device links to `{server}/d/agent?code=XXXX-XXXX-XXXX`: the dashboard signs the
visitor in if needed and opens the wizard with the code filled in. The link
approves nothing by itself.

### DELETE /api/v1/orgs/:org/agent-enrollment-tokens/:uid
Revoke an unused enrollment token.

## Agent inventory

Auth: org **admin**.

### GET /api/v1/orgs/:org/agents
List the org's enrolled agents, with their region, connection state, and last
heartbeat. Each row carries `version` — the agent's self-reported build
version (spec 2026-08-19-07), resolved from its `workers` row (the
`workers.version` column is the single source of truth; see
[../database-model/checks.md](../database-model/checks.md)). `null` means
"never reported" — an agent predating this feature, or one that has not sent
a claim frame yet — and must be rendered as **unknown**, never as drifted.
Detection only: nothing about this field gates, throttles or disconnects an
agent.

### PATCH /api/v1/orgs/:org/agents/:uid
Rename an agent: body `{"name": "..."}` (1 to 100 characters, trimmed). The
name is display only; the agent is not told, and its `SP_AGENT_NAME` is only
read at enrollment. Returns the agent row, as in the list.

### DELETE /api/v1/orgs/:org/agents/:uid
Deregister an agent. Its key is invalidated and further connects are refused.

### POST /api/v1/orgs/:org/agents/:uid/rotate-sealing-key
Ask a connected agent to rotate its sealing key (issue #1177 part B). The
server sends the unsolicited `rotate-key-request` frame down the agent's
socket and answers `202 {"status":"requested"}`; the agent then runs the
rotation on its own (`rotate-key` / `rotate-key-challenge` /
`rotate-key-proof`, see `server/internal/handlers/agentws/rotate.go`) and the
`agent.sealing_key_rotated` event records it. `409` with a reason `code`:
`AGENT_OFFLINE` (not seen lately, or no live connection on this replica),
`AGENT_CANNOT_ROTATE` (the agent does not report the `rotate-key` capability:
its identity comes from `SP_AGENT_KEYS`, operators run
`solidping agent keys rotate`), `ROTATION_IN_PROGRESS` (a sealed blob still
lists its previous key).

The agent list carries `canRotateKey` (the agent reports `rotate-key`) and
`previousRecipientFingerprint` (the replaced key, while a blob still lists it).

## Fleet-wide agent view

Auth: **superadmin** (not org-scoped — this is the only surface that can see
system agents, which have no owning org).

### GET /api/v1/system/agents
List every non-deleted agent across every organization, both org-enrolled and
platform-operated `kind=system` agents. Each row carries `kind` (`org` |
`system`) and `org` (owning org slug, `null` for system agents) in addition to
the fields returned by the org-scoped list above. Read-only: there is no
revoke action here — an org agent is revoked from its own org, and a system
agent is retired by removing its token from
`SP_SYSTEM_AGENT_ENROLLMENT_TOKENS`.
