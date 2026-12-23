# Deported Agents (Private Locations)

A **deported agent** is a SolidPing check worker that a customer runs inside
their own network. It monitors targets the cloud workers cannot reach — RFC1918
addresses, VPN-only hosts, air-gapped segments, databases behind a bastion —
without the customer opening a single inbound firewall port.

Shipped in **v0.5.0** (spec
[`2026-07-16-02-per-org-deported-agent-websocket`](../../specs/done/2026/07/2026-07-16-02-per-org-deported-agent-websocket.md)).
User-facing docs: [`web/docs/docs/features/private-locations.md`](../../web/docs/docs/features/private-locations.md).

> **Naming.** "Deported agent" is the internal/engineering term; the dashboard and
> public docs say **private location**. They are the same thing. The region a
> deported agent serves is a **private region**, written `@<region>` —
> org-relative, so an org rename touches nothing (spec 2026-08-13-01; the
> matching audit lives in [`../conventions/regions.md`](../conventions/regions.md)).

---

## At a glance

| | |
|---|---|
| **Artifact** | The same SolidPing binary/container, run with `SP_NODE_ROLE=agent` |
| **Transport** | Outbound-only WebSocket to `GET /api/v1/agent/ws` |
| **Enrollment** | One-shot token `spe_<64 hex>`, bound to (org, region), SHA-256 stored — *system agents use a multi-use token bound to a cloud region, see below* |
| **Steady-state auth** | Ed25519-signed request headers — no bearer credential exists after enrollment |
| **Secrets** | age/X25519-sealed to the agents of the region; server cannot decrypt private-only checks |
| **HA** | N agents per region, all recipients of the sealed envelope |
| **State** | No database, no HTTP server, no migrations on the agent side |

---

## Why it exists

The cloud worker pool lives in SolidPing's infrastructure. It can only reach
what is routable from there. Every serious monitoring buyer eventually has an
internal target — an intranet app, a Postgres primary, a Kubernetes control
plane — and the alternatives are all bad: publish it, poke a firewall hole, or
run a proxy the vendor can see through.

Deported agents invert the direction of trust: the agent dials out, and the
sensitive material never leaves the customer's boundary in a form SolidPing can
read.

---

## Execution model

### 1. Enrollment (once per agent)

1. An org admin creates a private region (`@dc1`) and mints an enrollment
   token. The token is displayed once; only its SHA-256 is persisted
   (`server/internal/agents/crypto.go`).
2. The operator starts the agent with `SP_AGENT_ENROLLMENT_TOKEN=spe_…`.
3. The agent generates **two keypairs locally** — Ed25519 (identity) and
   X25519/age (credential decryption) — and persists them to
   `SP_AGENT_KEYS_FILE` (mode `0600`). It logs only the *path*, never the keys.
4. It connects with `Authorization: Bearer spe_…`. The token is validated
   **before** the WebSocket upgrade
   ([`handlers/agentws/handler.go`](../../server/internal/handlers/agentws/handler.go)),
   then the agent sends an `enroll` frame carrying both **public** keys. The
   server atomically creates the `agents` row and marks the token used.

The private keys never leave the agent. The server stores public keys only, and
the agent never logs its own keys — not at INFO, not at DEBUG. The single
exception is opt-in and deliberate: `SP_AGENT_PRINT_KEYS=true` prints the base64
identity to stdout inside a `!!! PRIVATE KEY MATERIAL … !!!` banner (see
[Bootstrapping `SP_AGENT_KEYS`](#bootstrapping-sp_agent_keys)).

#### Bootstrapping `SP_AGENT_KEYS`

**The distroless runtime stage is deliberate** (smaller attack surface, no
shell to pivot from if the agent is ever compromised), and it has a direct
consequence here: there is no `base64`, no `tar`, no `sh` in the image, so
none of the exec-based recipes that look obvious actually work.

- `kubectl exec … base64 …` fails outright: `exec: "base64": executable file
  not found in $PATH`. Verified against the real image — a filesystem export
  of `ghcr.io/fclairamb/solidping:latest` has no `base64`/`tar`/`sh`/`bash`/
  `busybox` binary anywhere in it, and `docker exec <container> /bin/sh` fails
  with `stat /bin/sh: no such file or directory`.
- `kubectl cp` fails too, and for a different reason: it doesn't ask the API
  server to read the file directly, it execs `tar` **inside the pod** to
  stream the copy — same missing binary, same failure.
- `fly ssh console -C "…"` needs `hallpass` compiled into the image; it isn't.

What all three have in common is that they try to run something *inside the
agent container*. Nothing has to: **enroll in a throwaway Pod where an ordinary
`alpine` sidecar shares an `emptyDir` with the agent, and read the keys file
from the sidecar.** Verified in production on 2026-08-13 while standing up the
`@acme/s3ns-paris` agent on a GKE Autopilot cluster:

```bash
kubectl exec solidping-agent-enroll -c extract \
  -- sh -c "base64 /data/agent-keys.json | tr -d '\n'" \
  | kubectl create secret generic solidping-agent-keys --from-file=keys=/dev/stdin
```

Piping it means the key material never lands in a terminal, a shell history or
a log. The distroless constraint never applies to the sidecar: it is an ordinary
`alpine` image with a shell and `base64`, and it reads the file through the
shared volume rather than out of the agent container.

The steady-state deployment then runs from `SP_AGENT_KEYS` alone
(it wins over the keys file — see
[`config.go:183`](../../server/internal/config/config.go)), so the pod is
**stateless**: no volume to pin it to a node, nothing to migrate, nothing to
lose on recreate. That is the recommendation, and what our own production
deployment runs. The full sequence is in the public doc's
[Kubernetes section](../../web/docs/docs/features/private-locations.md#kubernetes).
Load-bearing details that are easy to miss:

- `securityContext.fsGroup: 65532` on the **enrollment** Pod — distroless
  `:nonroot` runs as uid 65532, and without the `fsGroup` the shared volume
  stays root-owned and the agent can't write the `0600` keys file at all.
- `SP_NODE_NAME` on the Deployment — without it the worker slug comes from the
  truncated pod hostname, so every restart lands on a new `workers` row.
- The Secret (plus whatever backup you take of it) is the **only** copy of the
  identity; losing it means revoking the agent and enrolling a new one.

**Do not document or recommend a PVC-backed identity.** Persisting `/data` on a
volume does work technically, but it is not the pattern we support: it pins the
pod to a `ReadWriteOnce` volume (forcing `strategy: Recreate`), makes the agent
stateful for no operational gain, and turns an ordinary volume loss into an
unrecoverable identity loss. The supported shapes are exactly two —
`SP_AGENT_KEYS` from an env var, or from a Secret. An earlier revision of this
page recommended a PVC on the (incorrect) grounds that Kubernetes had no
in-cluster extraction path; both that claim and the recommendation built on it
are withdrawn.

**Docker** has its own way out, and a simpler one: `docker cp` is implemented
daemon-side against the container's filesystem — it never execs anything inside
the container, so the missing shell doesn't matter. Also verified against the
real image:

```bash
docker cp <container>:/data/agent-keys.json - | tar -xO | base64 -w0
# or, against a named volume with no running container:
docker run --rm -v agent-data:/data alpine base64 -w0 /data/agent-keys.json
```

**`SP_AGENT_PRINT_KEYS=true` is a last resort, not a bootstrap procedure.**
It prints the banner-wrapped base64 to stdout, i.e. into whatever aggregates
container logs — Kubernetes' own log pipeline for a pod running in-cluster.
Because the in-container exec routes are broken, this flag looked like the
*de-facto only* Kubernetes path before the sidecar extraction above was
documented; it must not become the standard way to bootstrap an agent. Use it
only when the sidecar route is unavailable:
copy the banner-wrapped value into your secret store, then **unset the
variable and restart**, and treat that agent as compromised (revoke +
re-enroll) if the output was retained by a log drain. The flag is honoured on
every start, not just at enrollment, so an already-enrolled agent's value can
still be recovered this way without shell access.

### 2. Reconnection (every time after)

There is no long-lived bearer credential to steal. The agent signs each
connection with Ed25519 over the v2 canonical challenge
`"v2|" + method + "|" + requestURI + "|" + timestamp + "|" + nonce + "|" + hex(sha256(body))`
(`agents.SignatureChallengeV2`) — the full request URI (path AND query) and the
exact body bytes are bound into the signature; a reconnect carries no body, so
the hash covers the empty slice. It sends five headers:

```
X-Sp-Agent-Uid   X-Sp-Timestamp   X-Sp-Nonce   X-Sp-Signature   X-Sp-Signature-Version: 2
```

The legacy v1 challenge (`method|path|timestamp|nonce`, no version header) is
still verified for agents that have not upgraded, with a deprecation warning
logged at most once per agent per hour (with a `suppressed` count of the
requests in between) and every such request counted in
`solidping_agent_legacy_signature_requests_total{channel="http"|"reconnect"}`;
it covers neither query nor body and is slated for removal once the fleet has
migrated.

The timestamp is RFC3339. The server enforces a ±5 minute clock-skew window
(`agents.DefaultClockSkew`) plus an in-memory nonce replay cache
(`agents/nonce.go`) keyed by agent UID and retained for twice the skew.
Presence of `X-Sp-Agent-Uid` is what selects the signed path over the
`Authorization: Bearer spe_…` enrollment path.

The agent also sends `X-Sp-Agent-Boot-Id` (and `bootId` in the enroll frame): a
random ID generated once per process (spec 2026-11-14-03). It is not signed. The
server stores it on the agent's `workers` row (`boot_id`) and, when it changes,
frees the check-job leases the previous process left, so a restarted agent runs
them at once instead of after `lease_expires_at`. A reconnect with the same boot
ID (a network blip) keeps its in-flight leases. An agent that sends none keeps
the old behaviour.

### 3. Job flow

Versioned JSON frames over one WebSocket (`agents/protocol.go`):

| Direction | Frames |
|---|---|
| Agent → server | `enroll`, `claim {maxJobs}`, `result` |
| Server → agent | `hello`, `enrolled`, `jobs`, `ack`, `error`, `jobs-available` |

Claiming is a **pull** — the agent asks, the server answers. `jobs-available` is
a server-pushed *hint* that shortens latency on idle agents; it is an
optimization, and the poll remains the correctness guarantee. (This is what
[`2026-07-20-03-sub-minute-checks-idle-worker-poll`](../../specs/done/2026/07/2026-07-20-03-sub-minute-checks-idle-worker-poll.md)
tightened.)

A 25s probe on the server refreshes `last_seen_at`; the agent runs a
matching keepalive with drop detection and exponential-backoff reconnect
([`checkworker/backend/ws.go`](../../server/internal/checkworker/backend/ws.go)).

Server-side liveness is a state machine over observed traffic, not a blocking
round trip (spec
[`2026-09-28-03`](../../specs/todos/2026-09-28-03-agent-ws-ping-timeout-flapping.md),
[`agentws/keepalive.go`](../../server/internal/handlers/agentws/keepalive.go)).
Any client frame, the agent's own ping, or a pong is proof of life. A pinger
goroutine probes outside the event loop; one unanswered probe makes the
connection `stale` (WARN naming the agent, region, last observation and how long
the reader was blocked), any observation makes it `live` again, and only a
second consecutive silent cycle (~50 s) closes it as `ping_timeout`. Silence
is measured from when the previous unanswered probe was *sent*, so a frame that
lands while a probe is outstanding counts for that cycle. The reader
hands frames to the loop through a 64-slot buffer so it always returns to
`Read`, which is the only place `coder/websocket` processes pongs and answers
pings. The old design (unbuffered handoff + the loop blocking in `conn.Ping`)
parked the reader behind any frame sent just before a pong and killed busy,
healthy agents every few minutes. Metrics: `solidping_agent_ws_conn_stale_total`,
`solidping_agent_ws_conn_closed_total{reason}`, `solidping_agent_ws_reconnects_total`.

**Idle window** (`SP_AGENT_MAX_IDLE`, spec
[`2026-12-10-02`](../../specs/done/2026/12/2026-12-10-02-agent-idle-window.md),
[`agents/parameters.go`](../../server/internal/agents/parameters.go)). An agent
sets the longest silence it wants on the link with a `set-parameter` frame
(`{"type":"set-parameter","id":"7","name":"maxIdleSeconds","value":180}`), at any
point of the connection and as often as it likes. The server clamps it to 25 s to
30 min, stores it on the agent row (`agents.parameters`, a JSON column, copied to its
worker row), applies it at once and answers
`{"type":"parameter","id":"7","name":"maxIdleSeconds","value":180}`; 0 goes back
to the legacy cadence, an unknown name or a bad value gets an error frame, never
a close. The identity hello lists the accepted parameters with their stored
values (`"parameters":{"maxIdleSeconds":180}`), so the next connection starts
with the stored window, and an agent only sends `set-parameter` to a server that
lists it (an older one closes on unknown frame types). With a window, the server
pinger only probes after a window of silence from the agent (a wake that finds
recent traffic is a `skipped` probe that re-checks revocation and leaves
`last_seen_at` alone); the agent claims at 90% of the window (never more often
than once a minute), pings only after 1.5 windows without hearing from the
server (or at once when a request got no answer and nothing else was heard since,
which catches a phone that changed network), and polls worker tasks once per window. An idle agent then exchanges one
claim and its answer per window. **Liveness follows the window**: the agent and
its worker row count as offline after max(5 min, 5 x the window)
(`regions.LivenessWindow`), on every surface (private location monitor, region
health, placement, the Private Locations page, which shows the window and that
delay). The platform watchdog's stale-checks detector uses the same delay: a
check served only by agents with a window is reported once it has been silent for
longer than that. Measured on an idle agent: from about 290 sends an hour to about 15 at
`4m`.

**Reading an outage in the agent's log.** `agent connection lost` carries the
`uptime` of the connection; `agent reconnect attempt failed` and
`agent reconnected` carry `offline_for`, the time since the loss. All three add
`suspended` when the host slept through at least 5 s of that time
([`ws_suspend.go`](../../server/internal/checkworker/backend/ws_suspend.go)): the
wall clock moved on while Go's monotonic clock, and with it every timer, stood
still, which is why a retry can come minutes after its `retry_in`. A wall clock
stepped forward reads the same, and on Windows the monotonic clock keeps
counting, so nothing is reported. `suspended` with `no such host` on a phone
points at the phone (power saving, Wi-Fi off), not at the server. A dial that
gets no answer is the same outage as a dropped connection: the check worker logs
it once, then `Agent connection restored` with the number of failed claims.

### 4. Worker tasks (discovery and crawl)

Beyond check jobs, an agent can pull **worker tasks** (spec
[`2026-10-22-02`](../../specs/done/2026/10/)): longer units of work held under a
lease and run in slices, stored in `worker_tasks`
([database-model/worker-tasks.md](../database-model/worker-tasks.md)). They use
plain HTTP routes, not the WebSocket, with the same signed-header auth:

| Route | Purpose |
|---|---|
| `POST /api/v1/agent/tasks/claim` | `200` with a task, `204` when there is none |
| `POST /api/v1/agent/tasks/:uid/heartbeat` | Extend the lease. `410` once the task was canceled, which is how a cancel reaches the agent (30 s at most) |
| `POST /api/v1/agent/tasks/:uid/step` | Report a slice of progress or findings |
| `POST /api/v1/agent/tasks/:uid/finish` | Complete the task |
| `POST /api/v1/agent/tasks/:uid/fail` | Fail it with an error code |

The agent pulls: it asks only for the kinds it reported as capabilities,
`discovery` (a LAN scan chunk, spec 2026-10-22-04) and `crawl` (spec
2026-10-22-03). Discovery is opt-in per agent (`SP_AGENT_DISCOVERY_ENABLED`,
bounded by `SP_AGENT_DISCOVERY_CIDRS`). **A system agent must never set
`SP_AGENT_DISCOVERY_ENABLED`**: system agents serve every org, the task routes
refuse them, and `regions.StripTaskCapabilities` drops the capability they
report. The claim predicate is in the audit table of
[`../conventions/regions.md`](../conventions/regions.md).

---

## The security boundary

This is the part worth understanding before changing any of it.

**Private regions are a structural boundary, not a routing preference.**

- `regions.ValidateWorkerRegion` rejects any region containing `@`, so a cloud
  worker can never bind a private region. The DB check constraint on
  `workers.region` forbids it independently — two locks, different mechanisms.
- `regions.MatchesRegion` does prefix matching for cloud regions but
  **exact-equality only** when either side is private. A cloud worker's prefix
  match can never widen into an `@…` job.
- Agent claims are scoped **server-side** to the agent's `org_uid` and its exact
  bound region. The agent's own claim parameters are not trusted.
- The **`org_uid` half is now the load-bearing one.** Since regions are stored
  org-relatively, `@dc1` is unique only inside an org and two tenants can hold
  the identical string, so no path may rely on the region string alone. Every
  claim/dispatch/reseal path and its org predicate is enumerated in
  [`../conventions/regions.md`](../conventions/regions.md) — read that before
  adding a new one. The cloud claim lane, which deliberately has no org
  predicate, excludes `@…` jobs outright in SQL instead.

**Secrets are sealed to the agents, not to the server.**

Credentials for private-region checks are age-encrypted (X25519) to *all active
agents of the region* — multi-recipient, so HA doesn't cost you the guarantee.

- A check that runs **only** in a private region is **sealed-only**: SolidPing
  structurally cannot decrypt its credentials.
- A check spanning both private and cloud regions **dual-stores**:
  `checks.config_private` (v1 symmetric, server-readable, for the cloud leg) and
  `checks.config_sealed` (v2 age envelope, for the agent leg).
- On the agent dispatch path the server skips its own decrypt and ships
  `config_sealed` verbatim, stripping `config_private` structurally.

Consequence, deliberately: a private-region-only check whose secrets cannot be
sealed — because no agent has enrolled yet — is **rejected at write time** with
`VALIDATION_ERROR`. An earlier iteration silently fell back to a
server-decryptable envelope; that was reverted as wrong. Failing closed is the
feature.

---

## Operating an agent

No separate binary. Same container, different role:

| Env var | Default | Purpose |
|---|---|---|
| `SP_NODE_ROLE=agent` | — | Enables agent mode |
| `SP_AGENT_SERVER_URL` | — | **Required** — fails fast without it |
| `SP_AGENT_ENROLLMENT_TOKEN` | — | `spe_…`; one-shot for an org agent (first run only), multi-use for a platform one |
| `SP_AGENT_KEYS_FILE` | `/data/agent-keys.json` (falls back to `./agent-keys.json`) | Identity persistence |
| `SP_AGENT_KEYS` | — | Base64 identity JSON; wins over the file (Kubernetes secret) |
| `SP_AGENT_NAME` | hostname | Display name |
| `SP_AGENT_IGNORE_VERSION_DRIFT` | `false` in the image, `true` without `SP_RUNS_IN_IMAGE` | Pins the agent to its image: announces `autoUpgrade: false`, ignores `upgrade` frames ([agent-auto-upgrade.md](agent-auto-upgrade.md)) |
| `SP_AGENT_SELF_UPDATE` | `auto` | On an upgrade request, download, verify and exec the server's release binary: `auto` on Docker/Podman, `true` everywhere, `false` never ([agent-auto-upgrade.md](agent-auto-upgrade.md)) |
| `SP_AGENT_UPDATE_DIR` | `solidping-updates` next to the keys file (`/data/solidping-updates` in the image), else `<user cache dir>/solidping/updates` | Where the self-update keeps its downloaded binaries (two at most). Must be owned by the agent's user and not group- or world-writable (never `/tmp`), or self-update falls back to a restart. Only a binary the agent downloaded itself, with its `.sha256`, is started |
| `SP_AGENT_WRAPPER_NAME` | unset | Set by an app that launches the agent binary and owns its lifecycle, such as the Android app (`android`). Shown next to the agent's system on the agents pages. Leave it unset for a binary, container or service you run yourself |
| `SP_AGENT_WRAPPER_VERSION` | unset | That app's own version (not the agent's), shown with its name. Ignored without `SP_AGENT_WRAPPER_NAME` |
| `SP_AGENT_OS_NAME` | the distribution's `PRETTY_NAME` (Linux) | Replaces the OS name the agent reports, for a host where it cannot read it (Android has no `/etc/os-release`) |
| `SP_AGENT_MAX_IDLE` | unset | The longest silence the agent wants on its connection, as a duration (`4m`) or seconds (`240`). The server applies 25 s to 30 min, stores it, and counts the agent offline after 5 times the window (at least 5 min). When set, the agent and the server only exchange traffic when there is something to say or the window ran out: an idle agent sends one claim per window instead of pings every 25 s, a claim every minute and a task poll every 15 s. New jobs still reach it at once (the server pushes a hint), but a missed hint or a new worker task can wait up to one window. Meant for agents on metered or battery-powered links, such as a phone |
| `SP_AGENT_PRINT_KEYS` | `false` | **Prints private key material to stdout** — opt-in bootstrap only, honoured on every start; unset it again afterwards |

> These are read by a hand-rolled reader rather than koanf, because koanf
> collapses underscores to dots and `SP_AGENT_KEYS_FILE` would collide with
> `SP_AGENT_KEYS` (`server/internal/config/config.go`).

**`agent-keys.json` holds live private key material.** It is gitignored, but
treat it as a secret: back it up as one, mount it as one, and rotate by
re-enrolling if it leaks.

### IPv6 egress

Shipped by specs `2026-08-15-11` and `2026-08-16-02`. An agent **self-probes
its own egress** on every report (heartbeat / claim frame, memoized behind a
short TTL) and sends a generic `capabilities` array of the names it HAS (e.g.
`["ipv4","ipv6"]`) on the wire. The server stores it on the worker row
(`workers.capabilities`, **nullable**) and aggregates it per region.

The column carries **three** states, and NULL is the only unknown:
`null`/absent = never reported, `[]` = reported and has none, a populated array
= reported this exact set. A non-NULL array is authoritative and closed, so
absence from it means "no", never "unknown". Adding a capability is a pure
string addition — no migration, no column.

**Giving an agent IPv6.** Nothing in SolidPing turns IPv6 on — the agent
reports whatever its host can do, so this is a host/network job:

- The host needs a **default IPv6 route**, not just an address. The probe is a
  route lookup towards an off-link documentation address (`2001:db8::1`), so a
  link-local-only or loopback-only stack reports `false`.
- **Docker**: IPv6 is off by default. Enable it on the daemon
  (`"ipv6": true` plus a `fixed-cidr-v6`, or an IPv6-enabled user-defined
  network), or run the agent with `--network host` on a v6-capable host.
- **Kubernetes**: the pod needs a dual-stack (or v6) pod CIDR; `hostNetwork:
  true` is the shortcut when the node has v6 and the cluster does not.
- **Cloud VPS**: most images ship v4-only unless you explicitly attach the
  provider's IPv6 block and accept its router advertisements.

The change takes effect **within one TTL plus one heartbeat** — no agent
restart, because the probe runs at report time rather than at process start.

**Reading the advertised capability.** The value is exposed as
`capabilities: {"ipv4": …, "ipv6": "yes" | "no" | "unknown"}` on `GET /private-regions`
and on the region list, and rendered as a badge on the private-locations page
and in the check form's region picker.

**Built-in check types (spec 2026-11-26-02).** Customer-run agents drift from the
server's version, and an agent older than a check type would claim its jobs and
save a false failure. Each agent therefore reports one `check-type-<type>`
capability per built-in type it can run (`_` becomes `-`: a capability name is
`[a-z0-9-]+`, so not `check-type:http`), filtered by its activation gate. The
claim (`AgentScope.CheckTypes`, `checkjobsvc.CheckTypesFromCapabilities`) only
hands it jobs of those types, plus its plugin types and NULL types. An agent
reporting no `check-type-*` at all (built before this, or `capabilities: null`) is
legacy and only gets the frozen `legacyCheckTypes` (the v0.55.0 types, never
extended; a test fails if it lists an unregistered type). In-process cloud workers
are not filtered. `GET /private-regions` adds a `check-type-<type>` yes/no/unknown
verdict per type to `capabilities` (a legacy agent counts as running the legacy
list), and the check form marks a private region whose agents cannot run the type.
Saving stays allowed.

| Value | Means |
|---|---|
| `yes` | At least one **live** worker in the region reports IPv6 egress. Any-not-all: a job lands on one worker, so one capable worker is enough. |
| `no` | Live workers reported, and none of them has IPv6. |
| `unknown` | **Not reported yet** — no live worker at all, or only workers running a build predating this report. It is *not* "no": such a region may be perfectly capable. |

"Live" is `last_seen_at` inside `regions.WorkerLivenessWindow` (5 min), so a
region whose only v6 agent goes away stops advertising `yes` on its own.

> **The advertised value never gates execution.** It is a UI hint only. Pinning
> `ipVersion: ipv6` in a region advertising `no` produces a **warning, not a
> rejection**, the check is created, and it runs: the per-run
> `DialEgressProbe` pre-flight (`checkerdef/ipversion.go`) stays the sole
> authority. A region that regained IPv6 since its last heartbeat works
> immediately; one that lost it still fails with `ErrWorkerNoEgress` — *"run
> this check from a region with IPv6 egress"* — rather than a false DOWN.

### Build version

Shipped by spec `2026-08-19-07`, mirroring the `capabilities` precedent above
as closely as a scalar allows. An agent sends its own build version
(`internal/version.Get().Version`) on the enroll frame and on every claim; the
server writes it to the worker row (`workers.version`, **nullable**) from the
same throttled claim path that refreshes capabilities.

Unlike `capabilities`, this is a **two-state** column, not three: a real
build version is never the empty string, so there is no "reported, and has
none" answer to protect — only `NULL` (never reported) versus a reported
value. `NULL` is still the only unknown, and it must never be rendered as
"drifted": an agent that predates version reporting must not look broken.

**Reading it.** `version` appears on `GET /orgs/:org/agents` and
`GET /system/agents` (resolved from the agent's worker row, not a
denormalized column — see [../database-model/agents.md](../database-model/agents.md)),
and is rendered in the dashboard against this server's own version
(`useVersion()`):

| Comparison | Rendering |
|---|---|
| Agent version == server version | Plain text — nothing to flag |
| Agent version != server version | Amber "Drifted" badge |
| Drifted, agent pinned (`SP_AGENT_IGNORE_VERSION_DRIFT=true`) | "Drifted" plus a "Pinned" label |
| Agent version is `null` | Plain "unknown" text — **never** the drifted badge |

**Server-side drift WARN.** The server logs one WARN per connection when a
reported version differs from its own, skipped entirely when either side
looks like a dev/untagged build (`version.Version`'s default, `"dev"`) — so a
local dev loop or CI run never spams the log. The WARN itself is detection
only: it blocks, throttles or disconnects nothing (a Prometheus per-version
gauge is a possible follow-up, not shipped here). Remediation is the rolling
upgrade below.

**`serverVersion` in `hello`.** Every hello frame carries the server's
version (`ServerFrame.ServerVersion`, `omitempty`); older agents ignore it.

**`describe`, the agent's first frame (v0.78).** An identity `hello` with
`acceptsDescription` gets it on every connection, and again when the set changes:
`device`, `software`, `version`, `checkTypes`, `capabilities`
(`backend/ws_describe.go`, `agentws/describe.go`). It is stored in
`agents.description`, and claims then carry neither the set nor the version. Only
`software: "solidping"` follows the server's version
(`Agent.FollowsServerVersion`): any other program, such as `esp32-agent`, is never
outdated. When a described `solidping` agent comes back without describing itself
(a downgrade), its stored description is dropped at its first claim.

**`reportsOnce` in the identity `hello`** (agents and servers before
`describe`). A server that sets it keeps the
agent's capability set and version for the whole connection (`connState`). The
agent then sends them on the first claim of each connection, and the set again
only when it changes (`WSBackend.capabilityReport`); later claims omit both,
and the server scopes them with the connection's last set. It writes the set
and the version to the worker row only when a claim brought them, so a current
agent costs one write of each per connection. An older server omits the flag
and the agent sends both on every claim; an older agent ignores it, sends both
every time, and both are written on every throttled refresh, as before.
In-process workers write both at registration, and a heartbeat rewrites the set
only when it changed (`CheckWorker.updateHeartbeat`).

### Rolling upgrade and agent image registry

Drifted agents are asked to restart on the server's version, one per region at
a time, and pull `<server-host>/solidping:current` from the server's own
read-only registry: see [agent-auto-upgrade.md](agent-auto-upgrade.md). An
agent started with `SP_AGENT_IGNORE_VERSION_DRIFT=true` is pinned: never asked,
skipped in the rollout, its drift labelled "Pinned".

### Surfaces

- **Admin API** (under `/api/v1/orgs/:org`): `GET|POST /private-regions`,
  `DELETE /private-regions/:slug`, `POST /private-regions/:slug/liveness-monitor`
  (re-enable), `GET|POST /agent-enrollment-tokens`,
  `DELETE /agent-enrollment-tokens/:uid`, `GET /agents`, `DELETE /agents/:uid`.
- **Dashboard**: `/orgs/$org/organization/private-locations`, with a guided
  `/register` wizard.
- **CLI**: none yet — the `sp` CLI has no agent or private-location commands.
- **Platform (system) agents have none of the above.** Their tokens come from
  the API deployment's `SP_SYSTEM_AGENT_ENROLLMENT_TOKENS`, and their rows never
  surface on the org-admin API. See *System agents* below.

### Liveness monitor (spec 2026-09-25-05)

A private location's agent dying used to leave no trace: `last_seen_at` just
stopped moving. Three things now make it visible to the org, which is the only
party that can restart it:

- **`private-location` check type.** Passive, so the jobs node's
  `PassiveEvaluator` is its only claimer (NULL-region job, excluded from cloud
  and agent claims). `passiveVerdict` dispatches it by type to
  `privateLocationVerdict` (`checkworker/private_location_evaluation.go`), which
  reads the location's agents through `backend.PrivateLocationReader` (only
  `DirectBackend` implements it). Liveness is `regions.IsAgentLive` — the rule
  region health uses — so the monitor, the region-health report and the page's
  online badges cannot disagree. No agent enrolled and never evaluated: nothing
  is written, the check stays `created`, and `Check.AwaitingFirstAgent` keeps it
  out of the freshness sweep.
- **Lifecycle** (`handlers/checks/private_location_monitor.go`): created by
  `CreatePrivateRegion` through the normal `CreateCheck` path, removed by
  `DeletePrivateRegion`, backfilled by the startup job, re-ensured after every
  enrollment. Deleting the monitor sets `RegionDefinition.LivenessMonitorOff` in
  `custom_regions`. It is exempt from `MaxChecks`
  (`CheckType.IsQuotaExempt`) and from `maxChecksPerMinute` (passive).
- **Events.** `runAgentConnection` writes `agent.connected` / `agent.disconnected`
  (`ping_timeout`, `revoked`, `server_shutdown`, `error`), org agents only, on a
  detached goroutine tracked by `Handler.WaitForEvents`. `server_shutdown` is
  written synchronously: on shutdown `app/server.go` calls `Handler.Close()`
  (hijacked sockets are invisible to `http.Server.Shutdown`) and then
  `WaitForEvents`, so a deploy records one disconnect per connected agent.
  Both events of one connection carry the same 8-hex `connection_id` (shown as
  `#<id>` on the events page), so a disconnect that lands after the agent's
  reconnect still names the connection it closed.

---

## System agents (platform regions)

Shipped by spec
[`2026-07-27-01`](../../specs/todos/2026-07-27-01-fly-io-system-agents.md).

An agent now carries a **kind**:

| | `org` | `system` |
|---|---|---|
| Who runs it | the customer, in their network | SolidPing, e.g. a fly.io machine |
| Owning org | exactly one (`organization_uid` NOT NULL) | **none** (`organization_uid` NULL) |
| Region | private, `@<region>` | a **shared cloud region slug** |
| Claim scope | that org **and** that exact region | that exact region, **across every org** |
| Enrollment token | org admin mints it, strictly **one-shot** | env-seeded, **multi-use** and revocable |
| Credentials | sealed at *save* to the region's agents; server cannot read them | sealed at *claim* to the claiming agent |

The point: the deported-agent transport (outbound WebSocket, Ed25519 reconnects,
pull-based claiming, zero DB access) is exactly what SolidPing needs to run its
**own** cloud workers outside the cluster, instead of exposing PostgreSQL to a
fly machine across a continent. The wire protocol
(`server/internal/agents/protocol.go`) is unchanged apart from one added,
optional field (`execStart`, below) — a system agent speaks byte-identical
frames.

**Regions do not change.** System agents serve the *existing* cloud region
slugs, so fly is a drop-in replacement per region: no `fly-*` slugs, no
migration of any check's region set, nothing customer-visible. System agents do
not appear on the org-admin API at all (`ListAgents` / `ListAgentEnrollmentTokens`
stay org-filtered).

**Minting is env-seeded only.** `SP_SYSTEM_AGENT_ENROLLMENT_TOKENS` holds
comma-separated `region=spe_…` pairs, reconciled at boot by
`server/internal/app/systemagents.go` (each region validated with
`regions.ValidateWorkerRegion`). Removing an entry soft-deletes its token —
deleting the deployment secret is the revocation path. There is no `/api/mgmt`
endpoint and no org-admin route.

**Multi-use tokens, per-machine keys.** Fly secrets are app-wide, so a fleet
cannot carry one private key per machine in the environment. Instead every
machine generates its own keypair on boot and enrolls with the shared token; the
token's `use_count` is bounded only by an optional `max_uses`. Org tokens are
untouched — still atomically single-use.

**Seal at claim.** A cloud check's secrets live in the server-side envelope
(`config_private`), which the agent holds no key for. For a system agent the
server opens it and re-seals it to the agent's X25519 recipient at claim time,
shipping it in the same `configSealed` field — one wire format, no
plaintext-config branch, defense-in-depth beyond TLS. The same re-seal applies
to a tunneled job's SSH block. An envelope that cannot be opened drops the job
and records an explicit error result (the established decision-6 contract).

**Accounting parity.** The post-exec math (cost/delay EWMAs, effective deadline,
hysteresis lane) lives once in `scheduling.Params.PostExec`. The in-process
worker computes and persists it through `DirectBackend`; the shared server-side
`workers.Service.SubmitResult` now computes the same thing for results arriving
over the agent transport, so a region staffed by platform agents keeps fair
scheduling instead of degrading to unweighted FIFO. The agent transmits
`execStart` in the `result` frame for the delay sample; a result without it
folds cost and lane but leaves the delay EWMA alone. Agent clock skew is
harmless — the delay EWMA is telemetry and never steers claim order or lanes,
and the sample is floored at 0.

**Fleet hygiene.** Enroll-on-boot churns rows, so the global `agent_gc` job
(6 h, self-rescheduling) retires `kind='system'` agents unheard-from past a
configurable window (default 7 days), soft-deletes their `workers` rows, and
prunes consumed reconnect nonces. Org agents are user-managed and never touched.
The job now carries its own config across its self-reschedule — it used to pass
`nil`, so an operator override of the windows survived exactly one sweep.

**Supersede on enroll** (spec `2026-08-28-04`). The 7-day window is the backstop,
not the primary cleanup: a fixed-name deployment (k8s `SP_AGENT_NAME`) that is
not pinned with `SP_AGENT_KEYS` used to leave one row per restart for a week —
production showed seven live-looking rows for one agent. The enrollment
transaction now retires, atomically with the insert, every other `kind='system'`
row with the same `(region, name)` that is `active` and **provably not a live
fleet peer**: `last_seen_at` NULL or older than
`db.SupersededSystemAgentDisconnectWindow` (15 min, well above the WS heartbeat
cadence). Their `workers` rows go with them, through the same
`db.RetireAgentWorkerRows` helper the GC uses. Org agents are never candidates,
and fleets with per-machine names (fly machine IDs) never match a newcomer's
name — they stay the GC's business. See `server/internal/db/agentsupersede.go`.

**Shared nonce store.** The reconnect-replay guard moved from per-instance
memory to the `agent_nonces` table (`agents.NonceGuard` is the seam;
`agents.NonceCache` remains the in-memory, single-replica/no-DB implementation).
A multi-machine fleet reconnecting through a load balancer would otherwise let a
captured signature be replayed against a different replica. Fails closed.

Deploy reference: [`deploy/fly/`](../../deploy/fly/README.md) — `fly.toml`
template, the fly-region-code → SolidPing-slug mapping, the secret set, and the
multi-machine story.

---

## Competitive position

Private locations are table stakes at the top of the market and absent at the
bottom. The differentiator is **not** having them — it's who can read your
secrets. Surveyed 2026-07-20; see [sources](#sources).

| Vendor | Product | Transport | Enrollment auth | **Vendor can read check secrets?** | Plan gate |
|---|---|---|---|---|---|
| **SolidPing** | Private locations | Outbound WebSocket | One-shot token → **agent-generated** Ed25519 keypair | **No**, for private-only checks (age-sealed to the agent) | SaaS: 1/3/6/9 agents by plan · Self-hosted: unlimited |
| Checkly | Private Locations | Outbound, protocol undocumented | Shared API key | Yes | Team ($64/mo)+ |
| Datadog | Private Locations | Outbound HTTPS poll | SigV4 keys + RSA keypair (**vendor-generated**) | Yes | Usage-billed |
| New Relic | Synthetics job manager | Outbound HTTPS poll | Shared key, **non-rotatable** | Yes (vendor-held KMS) | Counts vs check budget |
| Grafana Cloud | Private probes | Outbound gRPC (streaming) | Per-probe bearer token | Yes (secrets proxy) | Per-execution |
| Site24x7 | On-Premise Poller | Outbound 443 | Shared Device Key | Yes | Starter+ (not Free) |
| SolarWinds Obs. | Synthetic private probe | Outbound gRPC | Ingestion API token | N/A — **secret-bearing checks disallowed** | — |
| Gatus | `external-endpoints` (DIY) | Outbound push | Static per-endpoint token | No — never sees the check at all | Free/OSS |
| BetterStack, Pingdom, StatusCake, UptimeRobot, Uptime Kuma, Hyperping | — | No capability | — | — | — |

**Where SolidPing wins**

1. **No commercial vendor in this set offers a control plane that cannot read
   check secrets.** Datadog comes closest architecturally, but generates the
   keypair server-side and stores test configs itself. New Relic's and Grafana's
   guarantees are RBAC and policy, not cryptography. SolarWinds sidesteps it by
   forbidding secrets on private probes entirely. The only vendor-blind design is
   Gatus's — and it achieves that by not distributing check config at all,
   surrendering server-side configuration and result detail.
   SolidPing's agent generates its own keypair locally and receives secrets
   sealed to it: cryptographic, not contractual.
2. **No self-hosted upcharge, and the SaaS free tier still includes one.**
   Checkly gates the feature entirely behind its $64/mo Team plan, and
   Site24x7 excludes its Free tier outright. SolidPing's SaaS Free plan ships
   1 agent (ladder: Free 1, Starter 3, Pro 6, Scale 9 — `maxDeportedAgents`,
   see [entitlements.md](entitlements.md)); self-hosted has no cap at all.
3. **Enrollment is one-shot and rotatable.** Everyone else ships a long-lived
   shared bearer secret; New Relic's explicitly cannot be rotated.
4. **Real multi-agent HA** with the sealed envelope addressed to every active
   agent. Grafana's model makes each probe its own billable location, which is
   not HA at all.
5. **Same binary, no second product.** Checkly, Datadog, New Relic and Site24x7
   all ship a distinct agent artifact; Site24x7's wants 16 GB RAM and 8 cores.

**Where we're behind**

1. ~~**Nonce replay protection is per-instance**~~ — **closed** by spec
   `2026-07-27-01`: the guard is the shared `agent_nonces` table, so a captured
   handshake is refused by every replica.
2. **No standby/failover story** comparable to Site24x7's designated standby
   poller and poller groups, and no documented sizing formula like Datadog's.
3. **No CLI.** Agent auto-update shipped with spec `2026-11-22-04` (rolling
   `upgrade` frame plus the server's own `<host>/solidping:current` registry,
   [agent-auto-upgrade.md](agent-auto-upgrade.md));
   Checkly and Datadog also ship Helm charts, which we do not.
4. **Revocation is not retroactive.** A revoked agent already saw past
   credentials; rotation is manual.
5. **Windows support** — Site24x7 and Datadog ship Windows service installers.

**Messaging hook.** Every competitor's private location answers "can your
monitoring reach my internal network?" Only SolidPing also answers "…without
your vendor being able to read the database password it uses to get there."

---

## Known gaps

Tracked honestly rather than in `TODO` comments — there are none in the agent
packages.

1. ~~Per-instance nonce cache~~ — **closed** (spec `2026-07-27-01`): shared
   `agent_nonces` table behind `agents.NonceGuard`, fail-closed.
2. `jobs-available` hints are per-instance — latency only, poll covers
   correctness.
3. Revocation is not retroactive.
4. ~~Agent-path jobs do not update cost/delay EWMAs or scheduler lanes~~ —
   **closed** (spec `2026-07-27-01`): `workers.Service.SubmitResult` runs the
   shared `scheduling.Params.PostExec` and releases the lease with the recomputed
   state, using the `execStart` the agent now sends.
5. ~~System agents have no management surface~~ — **closed** (spec
   `2026-08-05-01`): `GET /api/v1/system/agents` (superadmin-only) plus the
   dash0 server-page **Agents** tab give a fleet-wide, read-only view across
   every org agent and every platform-operated system agent — the latter
   otherwise invisible to any org-scoped endpoint. It flags an agent whose
   `last_seen_at` is stale (> 5 min while `active`) since the `agent_gc` job
   only reaps a silent system agent after 7 days. Revoking a system agent from
   this view is still out of scope — that stays the
   `SP_SYSTEM_AGENT_ENROLLMENT_TOKENS` removal path.
6. Browser sealing (spec 2026-11-08-01): `sealedSecrets` on the check write
   API, `GET /orgs/:org/sealing-recipients`, `origin` on sealed envelopes,
   org setting `security.browser_sealing.mode`, the claim filter on sealed
   fingerprints, and shared region keys (`sealing.region_keys`,
   `SP_AGENT_REGION_KEYS`, `region-key-<fp>` capability). Spec 2026-11-10-03
   added the peer re-wrap: `POST/GET /orgs/:org/sealing/rewrap` creates one
   `rewrap` worker task per flagged check (package `internal/rewraptask`),
   targeted with `worker_tasks.target_worker_uid` at one live agent that
   reports the `rewrap` capability and holds a key the blob lists. The agent
   opens the blob (`UnsealWithIdentities`) and seals it to the recipients the
   claim carries; the server validates it like a `sealedSecrets` write,
   swaps it compare-and-set (payload `envelopeSha256`), keeps `origin`, and
   copies it to the jobs. One task per check keeps a claim under 100 KiB, so
   nothing is chunked. A task still active after 5 min reads as `failed` /
   `timed_out`. The agent's operator can refuse re-wraps with
   `SP_AGENT_REWRAP_ENABLED=false` (spec 2026-11-10-04): no executor, no
   `rewrap` capability, and the server reports `rewrap_not_offered` when the
   key holders are online but none re-wraps. Also `solidping seal`, `solidping agent region-key generate`
   and `sealedSecrets` in config-as-code. Agent auto-update shipped later (spec
   `2026-11-22-04`, [agent-auto-upgrade.md](agent-auto-upgrade.md)).
   Spec 2026-11-11-01 binds a browser blob to its target: the plaintext carries
   `_binding` (`type` + SHA-256 of the canonical target fields, the checker's
   `TargetFields()`, `credentials/binding.go`, fixture shared with dash0 in
   `web/dash0/src/lib/__fixtures__/target-binding.json`). The agent
   (`checkworker/backend/ws_binding.go`) refuses a mismatch or a non-secret key
   with an error result; an unbound browser blob runs with a one-time warning
   and is listed `reason: unbound` on the Re-seal page (display-only envelope
   flag `bound`). The server answers `409 SEALED_TARGET_CHANGED` to a target
   change without new secrets. Re-wrap copies `_binding` verbatim.
   Spec 2026-11-11-02 stops taking the re-wrapping agent on its word: the
   task payload holds a challenge sealed to the one key the agent was picked
   for (`credentials/challenge.go`, only its hash `challengeSha256` is kept),
   and a result without the opened value is `invalid_result`. Region keys
   rotated away or removed are kept public-only in
   `sealing.retired_region_keys` so an old-key holder can still be challenged
   (`no_provable_key` otherwise). A passed result goes to a second agent
   (`rewrap_verify` kind, `rewrap-verify` capability, `rewraptask/verify.go`,
   created by the `rewrap` kind's End hook) that opens it, checks its keys
   (`credentials.OpenSealedPlaintext`) and compares it with the old plaintext
   when it can; only then is it stored. With no second holder online it is
   stored with the envelope flag `unconfirmed`, which `NeedsReseal` reads
   (Re-seal reason `unconfirmed`, outcome `done` + `not_confirmed`). Status
   folds the confirmation into the re-wrap's outcome. Enrollment refuses an
   X25519 key equal to a live agent's or a region key of the org.
7. Sealing key rotation (issue #1177 part B): `agents.sealing_public_key`
   (was `x25519_public_key`; the enroll frame keeps `x25519PublicKey`),
   `previous_sealing_public_key` and `agent_sealing_key_history` (fingerprints,
   the "never reuse a key" rule). The agent keeps `sealingIdentities` (newest
   first) in its keys file, written atomically; the classic `x25519*` fields
   stay on the key the server seals to, for older binaries. Frames
   `rotate-key` / `rotate-key-challenge` / `rotate-key-proof` and the
   unsolicited `rotate-key-request` (`agentws/rotate.go`, agent side
   `backend/ws_rotate.go`); refusal codes `ROTATION_*`. The identity hello
   carries `sealingFingerprints {current, previous}`: the agent completes a
   pending rotation when its newest key is not `current`, and drops an
   identity neither names. After a rotation the server re-wraps every check
   listing the old key on that agent (`rewraptask.RewrapAfterRotation`,
   `StartForAgent`); a blob sealed only to the re-wrapping agent's own keys is
   stored without a confirmation (`confirm: self`). `previous` is cleared after
   each store and by the hourly `agent_sealing_key_sweep` job. Admin action
   `POST /orgs/:org/agents/:uid/rotate-sealing-key`, capability `rotate-key`
   (writable keys file), CLI `solidping agent keys rotate`.

- **Hybrid (post-quantum) sealing keys** (issue #1177 part C). Keys are
   classic (`age1…`, stanza `X25519`) or hybrid (`age1pq1…`, ML-KEM-768 +
   X25519, stanza `mlkem768x25519`); `credentials.KeyKind` parses with the
   parser of the prefix's kind. A blob is all one kind; its envelope `alg` is
   `age-x25519` or `age-mlkem768x25519` and is checked against the stanzas.
   New keys are hybrid only: enrollment refuses a classic key
   (`SEALING_KEY_CLASSIC`), rotations (`ROTATION_WEAKER_KEY`) and region keys
   (`ErrInvalidRegionKey`) too. `PUT …/region-key` answers 409
   `REGION_KEY_NOT_DISTRIBUTED` when an active agent of the region does not
   report `region-key-<fp>` (`force: true` overrides). A per-agent region is
   classic while an active agent's current key is classic; blobs go only to
   keys of the region's kind (`sealing.RecipientsForRegions`). There a hybrid
   key waits in `agents.next_sealing_public_key` (hello `sealingFingerprints.next`,
   the agent does not resend it). The first one opens a window (org parameter
   `sealing.region_windows`); `sealingswitch.Service.Evaluate` (on enrollment,
   rotation, revocation and in the hourly `agent_sealing_key_sweep`) switches
   when every agent has a hybrid key, or after 30 days with one converted
   agent: next -> current, current -> previous, agents without a hybrid key
   are out of sync (current empty, classic key in previous), events
   `private_region.sealing_switched` / `agent.out_of_sync`, re-wrap on each
   converted agent. One transaction under the advisory lock class
   `ClassSealingRegionSwitch`. An out-of-sync agent registering a hybrid key
   adopts it at once and `RewrapRegion` adds it. Emails
   (`agents-sealing-keys.html`): 24 h into the window, 7 days before the
   switch, at the switch with out-of-sync agents, and once per org
   (`sealing.classic_notice_sent`) for classic region keys or read-only
   classic agents.

Open bug: [`2026-07-20-02-private-locations-token-dialog-dirty-rendering`](../../specs/todos/2026-07-20-02-private-locations-token-dialog-dirty-rendering.md)
— enrollment-token dialog renders fragments outside the dialog on the dev deploy.

---

## Code map

| Area | Path |
|---|---|
| Agent-mode entrypoint | `server/internal/agentmode/agentmode.go` |
| Token mint/hash, signing, nonces, frames | `server/internal/agents/` |
| WebSocket server | `server/internal/handlers/agentws/handler.go` |
| Admin API | `server/internal/handlers/agents/` |
| Agent-side client | `server/internal/checkworker/backend/ws.go` |
| Claim scope (`AgentScope`) | `server/internal/checkworker/checkjobsvc/service.go` |
| Shared submit path / accounting | `server/internal/handlers/workers/service.go` |
| Post-exec math | `server/internal/checkworker/scheduling/scheduling.go` (`PostExec`) |
| System-token seeding | `server/internal/app/systemagents.go` |
| Fleet GC | `server/internal/jobs/jobtypes/job_agent_gc.go` |
| Liveness monitor (evaluation) | `server/internal/checkworker/private_location_evaluation.go` |
| Liveness monitor (lifecycle) | `server/internal/handlers/checks/private_location_monitor.go` |
| Shared agent liveness rule | `server/internal/regions/liveness.go` |
| Region rules | `server/internal/regions/regions.go` |
| Egress self-probe | `server/internal/checkers/checkerdef/egress.go` (built on `ipversion.go`'s `DialEgressProbe`) |
| Region capability aggregation | `server/internal/regions/capabilities.go` |
| Capability badge (UI) | `web/dash0/src/components/shared/ipv6-capability.tsx` |
| Version drift WARN | `server/internal/handlers/agentws/handler.go` (`warnOnVersionDrift`) |
| Version badge (UI) | `web/dash0/src/components/shared/agent-version.tsx` |
| Sealing key rotation | `server/internal/handlers/agentws/rotate.go`, `server/internal/checkworker/backend/ws_rotate.go`, `server/internal/db/agentsealing.go` |
| Sealing | `server/internal/crypto/credentials/sealing.go` |
| Models | `server/internal/db/models/agent.go` |
| Migrations | `server/internal/db/{postgres,sqlite}/migrations/006_v0_5_0.up.sql`, `008_v0_7_0.up.sql`, `014_v0_17_0.up.sql` (worker-version section) |
| Fly deploy reference | `deploy/fly/` |
| Dashboard | `web/dash0/src/routes/orgs/$org/organization.private-locations*.tsx` |
| E2E | `web/dash0/e2e/private-locations.spec.ts`, `deported-agent-wizard.spec.ts`, `check-region-ipv6-capability.spec.ts` |

## Related

- [conventions/regions.md](../conventions/regions.md) — region naming and matching
- [conventions/runners.md](../conventions/runners.md) — worker pools and fetching
- [features/config-as-code.md](config-as-code.md) — `${env:}`/`${param:}` secret references
- SSH tunnels ride the agent path too — see
  [`2026-07-18-07-ssh-tunnel-on-deported-agents`](../../specs/done/2026/07/2026-07-18-07-ssh-tunnel-on-deported-agents.md)

## Sources

Competitor claims surveyed 2026-07-20 from vendor documentation: Checkly
(`checklyhq.com/docs/private-locations/`), Datadog
(`docs.datadoghq.com/synthetics/platform/private_locations/`,
`docs.datadoghq.com/data_security/synthetics/`), New Relic
(`docs.newrelic.com/docs/synthetics/synthetic-monitoring/private-locations/`),
Grafana (`grafana.com/docs/grafana-cloud/testing/synthetic-monitoring/set-up/set-up-private-probes/`),
Site24x7 (`site24x7.com/help/getting-started/on-premise-poller.html`),
SolarWinds Observability, Gatus (`github.com/TwiN/gatus`), BetterStack
(`betterstack.com/docs/uptime/monitoring-private-networks/`), Pingdom,
StatusCake, UptimeRobot, Hyperping, Uptime Kuma.

Pricing observed 2026-07-20 and will drift — re-verify before using in
customer-facing material.
