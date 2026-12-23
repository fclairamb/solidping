---
sidebar_position: 11
title: Private Locations & Agents
---

# Private locations & deported agents

Monitor infrastructure that is **not reachable from SolidPing's cloud workers** —
private networks, on-prem datacenters, VPC-internal services — by running an
**org-scoped deported agent** inside your own network.

Key properties:

- **Outbound-only WebSocket** — the agent dials out to the SolidPing server;
  no inbound ports, no VPN, firewall-friendly.
- **One-shot enrollment** — the agent enrolls with a single-use `spe_` token,
  generates its own keypairs locally, and sends only the public halves to the
  server. The server never stores a usable agent credential.
- **No access to org data** — the agent's protocol is exactly *claim work /
  submit results*: check jobs, the listings of checks with discovery on (LAN
  listings only when its operator opts in), and crawls. It cannot read configuration, list checks, or touch any other org
  data, and the server enforces this — it does not trust the agent.
- **Version-aware** — an agent only receives the check types it reports it can run, so an agent older than a new check type never fails its checks; the check form warns when a location's agents need an upgrade.
- **Region-sealed credentials** — secrets for checks that target *only* your
  private location are encrypted (with [age](https://age-encryption.org)
  X25519) to your agents' public keys **at write time**. The server cannot
  decrypt them afterwards.
  To keep the server from ever seeing them, seal them in your browser:
  [browser-sealed secrets](./browser-sealed-secrets.md).

:::tip Run it on a phone
The agent also ships as an Android app: a spare phone on your Wi-Fi, office LAN or mobile data
becomes a private location. See [Android agent app](./android-agent.md).
:::

:::note Your own worker
The agent protocol is documented: to run checks from a stack of your own
instead of the `solidping` binary, see
[Agent WebSocket protocol](/internal/agent-websocket-protocol).
:::

## 1. Create a private location

In the dashboard: **Organization → Private locations → Add location**. A
location is an org-private region with a slug like `dc1`; its region identity
is `@<slug>` (e.g. `@dc1`) — org-relative, because the organization is already
implied by the URL and by every row that stores it, so **renaming your
organization never breaks a private location**. Cloud workers can structurally
never match an `@…` region — private locations are served exclusively by your
agents.

> The older fully-qualified spelling `@<org>/<slug>` is still accepted on input
> (for your organization's current or previous slug) and is normalized away;
> existing installs are rewritten automatically on upgrade.

## 2. Mint an enrollment token

On the location's row, mint an **enrollment token** (`spe_…`). It is shown
**exactly once** (the server stores only its hash), enrolls **exactly one
agent**, and expires after 24 hours by default.

### Or add a small device by its code

*Since v0.78.* A small board such as an ESP32 is set up from a phone, with a
setup code instead of a container command:

1. On the phone, open **Private locations → Register an agent**, pick the
   location and select **Get a setup code**, then **Copy the setup code**.
2. If the board was set up before, hold its button for 5 seconds, until its blue
   light stays on.
3. In the phone's Wi-Fi settings, join the board's network, `SolidPing-XXXX`. Its
   setup page opens.
4. Choose your Wi-Fi, type its password, paste the code in the **Setup code**
   field and select **Connect**. The board connects before its own network closes.

The setup code holds the address of your server and an enrollment token: it
enrolls one device, once, within 24 hours. Set a board up again with a new setup
code to move it to another location, or to bring it back after you revoked it.

Without a setup code, the board shows a **device code** like `7K3M-Q9WD-2HXA`
once it is on your Wi-Fi, and a link to copy. Open the link in your browser, pick
the location, check that the code is the one of your board and select **Add the
device**. You can also type the code in **Register an agent**. A board that waits
for more than 10 minutes asks less and less often, up to once a day: press its
button once to make it ask at once.

Only enter the code of a device you own: the device behind the code joins your
private location. A device counts as one agent, and never receives a check that
has stored credentials. To remove it, revoke it in the agent list.

## 3. Run the agent

The agent is the standard SolidPing container in agent mode — no separate
binary, no database. (On Android, install the [Android agent app](./android-agent.md)
instead and paste the token there.)

With Docker:

```bash
docker run -d --name solidping-agent \
  --restart unless-stopped \
  -v agent-data:/data \
  -e SP_NODE_ROLE=agent \
  -e SP_AGENT_SERVER_URL=https://solidping.example.com \
  -e SP_AGENT_ENROLLMENT_TOKEN=spe_… \
  solidping.example.com/solidping:current
```

`solidping.example.com/solidping:current` is served by your SolidPing server
itself and always resolves to the image of **the server's own version** (see
[Keeping agents on the server's version](#keeping-agents-on-the-servers-version)).
If you would rather pin an image, use the tag matching your server, e.g.
`ghcr.io/fclairamb/solidping:0.54.0` — not `:latest`, which runs agents newer
than a server you pinned. The dashboard's snippets fill in the right reference
for you.

On first start the agent:

1. generates an **Ed25519 identity keypair** (used to sign every reconnect)
   and an **X25519 encryption keypair** (credentials are sealed to it),
2. connects with the enrollment token and enrolls (the token is consumed
   atomically — it can never enroll a second agent),
3. persists its identity to `/data/agent-keys.json` (`SP_AGENT_KEYS_FILE`,
   mode `0600`).

The agent logs the *path* it wrote, never the keys themselves: that file holds
the private key material that authenticates the agent and decrypts every
credential sealed to it, and container stdout ends up in your log aggregator.

Every later connection authenticates with an Ed25519 signature over
`method|requestURI|timestamp|nonce|sha256(body)` (±5 minutes of clock skew,
replay-protected) — there is no bearer token to steal, and the database only
ever holds public keys.

### Docker checks through the local socket

To run [Docker checks](./check-types.md#docker) against the agent host's
daemon, mount its socket and add the socket's group: the image runs as uid
`65532`, which cannot open a `root:docker` `0660` socket on its own.

```bash
docker run -d --name solidping-agent \
  --restart unless-stopped \
  -v agent-data:/data \
  -v /var/run/docker.sock:/var/run/docker.sock:ro \
  --group-add "$(stat -c %g /var/run/docker.sock)" \
  -e SP_NODE_ROLE=agent \
  -e SP_AGENT_SERVER_URL=https://solidping.example.com \
  -e SP_AGENT_ENROLLMENT_TOKEN=spe_… \
  solidping.example.com/solidping:current
```

In Docker Compose, the same is `group_add: ["<gid>"]`, with the gid from
`stat -c %g /var/run/docker.sock`.

### Getting the `SP_AGENT_KEYS` value

The identity is generated **in the container on first start**. Read it out
once, keep it in your secret store, and inject it as `SP_AGENT_KEYS`: the agent
then holds no local state, so its pod or container can be rescheduled,
restarted or rebuilt freely.

Reading it out is the only fiddly part, because the agent image's runtime stage
is distroless (`gcr.io/distroless/static-debian13:nonroot`): no shell, no
`base64`, no `tar`. That rules out the commands that look like the obvious
first move:

- `kubectl exec … base64 …` fails: `exec: "base64": executable file not found
  in $PATH`.
- `kubectl cp` fails too — it streams the copy through `tar` running **inside
  the container**, and distroless doesn't ship that either.
- `fly ssh console` needs `hallpass` baked into the image; it isn't there.

The answer in every case is the same: read the file from somewhere **other than
the agent container**.

**Kubernetes** — run the first start in a throwaway Pod that shares an
`emptyDir` with an ordinary `alpine` sidecar, then read the file from the
*sidecar*. Piping it straight into the Secret keeps the key material off your
terminal as well as out of the logs:

```bash
kubectl exec solidping-agent-enroll -c extract \
  -- sh -c "base64 /data/agent-keys.json | tr -d '\n'" \
  | kubectl create secret generic solidping-agent-keys --from-file=keys=/dev/stdin
```

The enrollment Pod that goes with it is in [Kubernetes](#kubernetes) below.

**Docker** — `docker cp` reads
the container's filesystem from the daemon side — it doesn't execute anything
inside the container, so the missing shell/`base64`/`tar` don't matter:

```bash
# straight from the daemon — no shell or tar needed inside the container
docker cp <container>:/data/agent-keys.json - | tar -xO | base64 -w0

# or, against a named volume with no running container at all:
docker run --rm -v agent-data:/data alpine base64 -w0 /data/agent-keys.json
```

**Last resort — `SP_AGENT_PRINT_KEYS=true`.** If neither of the above is an
option, start the agent once with `SP_AGENT_PRINT_KEYS=true`. It prints the
base64 identity to stdout inside a `!!! PRIVATE KEY MATERIAL !!!` banner —
i.e. into whatever aggregates your container logs. Copy it into your secret
store, then unset the variable and restart — and treat the agent as
compromised (revoke and re-enroll it) if that output was retained by a log
drain.

### Environment variables

| Variable | Default | Purpose |
|---|---|---|
| `SP_NODE_ROLE` | — | Set to `agent` to enable agent mode. Implied when `SP_AGENT_ENROLLMENT_TOKEN` or `SP_AGENT_KEYS` is set and no role is given |
| `SP_AGENT_SERVER_URL` | `https://solidping.io` | The SolidPing server base URL |
| `SP_AGENT_ALLOW_INSECURE_SERVER` | `false` | The agent refuses a cleartext `http://` server URL (TLS is the only proof of the server's identity), except for `localhost`/loopback. Set `true` to accept it on a trusted network: a warning is logged at every start and the peer re-wrap is turned off unless `SP_AGENT_REWRAP_ENABLED=true` is set |
| `SP_AGENT_ENROLLMENT_TOKEN` | — | One-shot `spe_` token (first run only). If the server no longer knows the persisted identity (the agent was deleted), the agent enrolls again with this token |
| `SP_AGENT_KEYS_FILE` | `/data/agent-keys.json` | Where the identity JSON is persisted |
| `SP_AGENT_KEYS` | — | Base64 identity JSON for env-only deployments (wins over the file) |
| `SP_AGENT_NAME` | hostname | Display name shown in the dashboard, sent at enrollment. Rename the agent later with the pencil icon on the Private locations page |
| `SP_NODE_NAME` | hostname | Pins the worker identity. Without it the worker slug is derived from the (truncated) hostname, so a pod that gets a new name on every restart lands on a new `workers` row each time |
| `SP_EGRESS_ALLOW_PRIVATE` | `true` on an agent | Whether checks may reach non-public addresses. An agent exists to reach your private network, so it allows them unless you set `false`. See [Egress policy](/configuration/egress-policy) |
| `SP_AGENT_DISCOVERY_ENABLED` | `false` | Lets this agent run the listings of [`lan-scan` checks](#scan-the-locations-network). Never set it on a system agent |
| `SP_AGENT_DISCOVERY_CIDRS` | — | Comma-separated IPv4 prefixes a LAN listing may probe, e.g. `10.0.0.0/8,192.168.0.0/16`. Required when discovery is enabled |
| `SP_AGENT_CHECK_DISCOVERY_ENABLED` | `true` | Lets this agent list what the targets of its checks hold, for the checks with [discovery from a check](./discovery.md#from-a-check) on. Set `false` and the agent stops reporting the `check-discovery` capability: the listings of the location wait for another agent, or show `no_capable_worker` |
| `SP_AGENT_REWRAP_ENABLED` | `true` | Lets this agent [re-seal sealed secrets](./browser-sealed-secrets.md#re-sealing-on-an-agent) for the recipients the server sends. Set `false` on every agent of a location to keep the server out of that loop entirely |
| `SP_AGENT_IGNORE_VERSION_DRIFT` | `false` in the container image, `true` for a binary | Pins this agent to the version it runs: it tells the server it does not auto-upgrade and ignores upgrade requests. It still reports its version, so it keeps its "Drifted" badge, labelled "Pinned". See [Keeping agents on the server's version](#keeping-agents-on-the-servers-version) |
| `SP_AGENT_SELF_UPDATE` | `auto` | On an upgrade request, download the server's release binary, verify it and run it in place instead of only exiting. `auto` does it on Docker and Podman, `true` everywhere (Kubernetes included), `false` never. See [Self-update](#self-update) |
| `SP_AGENT_UPDATE_DIR` | `solidping-updates` next to the keys file (`/data/solidping-updates` in the image), else `<user cache dir>/solidping/updates` | Where a self-updating agent keeps the binaries it downloaded (two at most). Must be owned by the agent's user and not group- or world-writable (never `/tmp`), or self-update falls back to a restart. Only a binary the agent downloaded itself, with its `.sha256`, is started |
| `SP_AGENT_WRAPPER_NAME` | unset | Set by an app that launches the agent binary and owns its lifecycle, such as the Android app (`android`). Shown next to the agent's system on the agents pages. Leave it unset for a binary, container or service you run yourself |
| `SP_AGENT_WRAPPER_VERSION` | unset | That app's own version (not the agent's), shown with its name. Ignored without `SP_AGENT_WRAPPER_NAME` |
| `SP_AGENT_OS_NAME` | the distribution's `PRETTY_NAME` (Linux) | Replaces the OS name the agent reports, for a host where it cannot read it (Android has no `/etc/os-release`) |
| `SP_AGENT_MAX_IDLE` | unset | The longest silence the agent wants on its connection, as a duration (`4m`) or seconds (`240`). The server applies 25 s to 30 min, and counts the agent offline after 5 times the window (at least 5 min); the Private Locations page shows both. When set, the agent and the server only exchange traffic when there is something to say or the window ran out: an idle agent sends one claim per window instead of pings every 25 s, a claim every minute and a task poll every 15 s. New jobs still reach it at once (the server pushes a hint), but a missed hint or a new worker task can wait up to one window. Meant for agents on metered or battery-powered links, such as a phone |
| `SP_AGENT_PRINT_KEYS` | `false` | Prints the agent's **private key material** to stdout — opt-in bootstrap only (honoured on every start); unset it again afterwards |
| `SP_SERVER_LISTEN` | `:4000` | Only its port is used: the agent answers its [container healthcheck](#container-healthcheck) on `127.0.0.1` at that port |

**Version reporting needs no configuration.** Every agent automatically
reports its own build version on connect and on every claim — there is no
env var to set. If an agent's version ever drifts from the server it talks
to, that shows up on **Server → Agents** (superadmin) or on this
organization's **Private locations** page as an amber "Drifted" badge next
to the agent, so identifying a stale deployment no longer means shelling
into every machine one by one. An agent that predates this feature simply
shows as "unknown" — never as drifted. A drifted agent is also asked to
upgrade itself, see below.

### Container healthcheck

The image's `HEALTHCHECK` runs `solidping healthcheck` every 30 seconds. An
agent answers it on `127.0.0.1:4000` only (nothing is published): healthy
while it is connected to its server, unhealthy after about 90 seconds without
that connection. Agents up to 0.54.1 had no such endpoint and always showed
as unhealthy in Docker.

If another process already uses that port on the same network namespace (for
example a SolidPing server next to the agent with `network_mode: host`), the
agent logs `Health listener not started` and keeps running: set
`SP_SERVER_LISTEN` to a free port, or disable the healthcheck.

### Keeping agents on the server's version

When an agent reports a version older than the server's, the server asks it
to upgrade: the agent stops claiming checks, finishes the ones it is
running, closes its connection and **exits with status 0**. Whatever supervises
it (kubelet, Docker, systemd) starts it again, and with the image reference
below it comes back on the server's version.

- **One agent per location at a time.** The server waits for that agent to
  reconnect on its version (up to 10 minutes) before asking the next one, so a
  location with several agents keeps running checks throughout. A location with
  a single agent is upgraded too, with a short gap while it restarts. An agent
  that does not come back in time is logged at WARN and the next one is asked.
- **One request per server version.** An agent that restarts and comes back on
  its old version (a pinned tag such as `:0.59.0`, or a restart that reuses
  the image already on the machine) is not asked again until the server's
  version changes, and the next agent is asked right away. It restarts once
  for nothing, at most, per server upgrade.
- **Agents older than v0.54** do not know the upgrade request: the server never
  sends them one and skips them in the rollout. Upgrade them by hand once (pull
  the image again and restart them); from then on they follow the server.
- **Agents newer than the server are left alone**: restarting cannot take an
  agent back to an older version, so the server does not ask. An
  up-to-date agent also ignores a request to a version that is not newer than
  its own (an older server may still send one). Such an agent keeps the "Drifted" badge
  until the server catches up. To roll agents back with the server, recreate
  them on its image.
- **Development builds are left alone**: nothing happens when the server or the
  agent is an untagged (`dev`) build, or one whose version cannot be compared.
- **Turning it off**: set `SP_AGENTS_AUTO_UPGRADE=false` on the **server**. It
  applies to every agent, private locations and platform-operated agents alike.
- **Pinning one agent**: set `SP_AGENT_IGNORE_VERSION_DRIFT=true` on the
  **agent** (for instance while you test a release on one machine). The server
  never asks it to upgrade and skips it in the rollout, so it never makes the
  other agents of its location wait. The drift stays visible: a warning in the
  server log and the "Drifted" badge, with a "Pinned" label next to it.

The image has to be pulled again when the agent restarts, which is what the
server's own registry is for:

- **The registry** answers at the root of your server's host:
  `<server-host>/solidping:current`. It needs HTTPS (Docker and containerd
  refuse a plain-HTTP registry) and the host root: a server published under a
  path prefix cannot serve it, so pin `ghcr.io/fclairamb/solidping:<version>`
  there instead. From the first pull on, it keeps the image of the server's
  own version in the server's
  [file storage](../configuration/file-storage.md#what-it-holds), so agents
  can restart while `ghcr.io` is down. A
  pinned release of the same or the previous minor is kept too, after its
  first pull (at most one new one per hour). Older tags are fetched from
  `ghcr.io`, their layers downloaded straight from GitHub's CDN.
- **Not a container (a binary, a systemd service)**: restarting runs the same
  binary again, so an upgrade cannot work, and a supervisor that only restarts
  on failure (systemd's `Restart=on-failure`) would leave the agent stopped. A
  binary agent is therefore pinned by default: it ignores upgrade requests and
  keeps running. Upgrade it by hand together with the server, or run it from
  `<server-host>/solidping:current` as above so it follows the server on its
  own. The image sets `SP_RUNS_IN_IMAGE=true`, which is how the agent tells
  the two apart.
- **Kubernetes**: use `imagePullPolicy: Always` (as in the manifests below).
  The kubelet pulls `current` again on every container restart, so exiting is
  enough.
- **Docker / Docker Compose**: a restart policy (`unless-stopped`, `always`)
  restarts the container **on the image already on the machine** — it never
  pulls. Use `restart: unless-stopped` or `always` (not `on-failure`: the agent
  exits 0; with no policy at all, as in a bare `docker run`, the first upgrade
  request stops the agent for good) and add an updater that pulls the new image, for example a systemd
  timer next to your `docker-compose.yml`:

  ```ini
  # /etc/systemd/system/solidping-agent-update.service
  [Unit]
  Description=Pull and restart the SolidPing agent on a new image

  [Service]
  Type=oneshot
  WorkingDirectory=/opt/solidping-agent
  ExecStart=/usr/bin/docker compose pull
  ExecStart=/usr/bin/docker compose up -d
  ```

  ```ini
  # /etc/systemd/system/solidping-agent-update.timer
  [Unit]
  Description=Check for a new SolidPing agent image

  [Timer]
  OnBootSec=5min
  OnUnitActiveSec=15min

  [Install]
  WantedBy=timers.target
  ```

  ```bash
  sudo systemctl enable --now solidping-agent-update.timer
  ```

  `docker compose up -d` only recreates the container when the pulled image
  changed, so the timer is a no-op the rest of the time. The registration
  wizard shows the same timer as a copy-paste command under its docker compose
  tab.

  A container started with a plain `docker run` has no updater: it stays on
  its version until you pull the image and recreate the container by hand.
  Move it to Docker Compose to follow the server on its own.

#### Self-update

Without such a timer, a Docker or Podman agent asked to upgrade would come
back on its old image. So by default (`SP_AGENT_SELF_UPDATE=auto`) an agent
in a container updates **its own binary** instead: while it drains, it
downloads `solidping-linux-<arch>.gz` of the server's version through the
server (`GET /api/v1/agent/releases/<version>/<asset>`, signed with the
agent's key, redirected to the GitHub release), checks its sha256 against the
release's `solidping-checksums.txt`, then replaces itself with it without
leaving the container. The dashboard then shows "self-updated, image vX"
next to its version.

| Runtime | `auto` | `true` | `false` |
|---|---|---|---|
| Docker, Podman | self-update | self-update | exit, the restart policy restarts it (same image) |
| Kubernetes | exit, the kubelet pulls the image (`imagePullPolicy: Always`) | self-update | exit |
| Binary (not in the image) | pinned, nothing happens | pinned, nothing happens | pinned, nothing happens |

- **It never applies** to a pinned agent (`SP_AGENT_IGNORE_VERSION_DRIFT=true`,
  the default for a binary) nor to a development build.
- **Any failure falls back to the exit**: a failed download, a checksum
  mismatch, a read-only or `noexec` `SP_AGENT_UPDATE_DIR`, an update directory
  another account can write to, an exec error. The agent then exits 0 as
  described above. Point `SP_AGENT_UPDATE_DIR` at a private, writable directory
  that allows execution if the default does not.
- **Restarts keep the new version**: when the container restarts, the agent
  starts the highest binary it downloaded that is newer than the image's own.
  A downloaded binary that fails to reach the server twice in a row is
  deleted, and the agent runs the image's binary again.
- **Disk use is bounded**: the agent keeps the binary it runs and the
  previous one, and deletes the rest.
- **Known limit**: only the binary is updated. The rest of the image (its base
  layers, its CA certificates, Chromium for browser checks) stays the old one
  until the container is recreated. Pulling the image (the timer above, or
  `imagePullPolicy: Always`) stays the recommended path; self-update is the
  safety net.

When the server asked an agent to upgrade and it came back on its old version,
the dashboard says so next to its version, with the fix for its runtime.

### Kubernetes

Keep the identity in a Secret and inject it as `SP_AGENT_KEYS`. The agent then
needs no volume at all, which is what you want in a cluster: the pod is
stateless, so it can be rescheduled onto any node, recreated, or rebuilt from
the manifest without ever losing or migrating storage.

Enrollment happens **once**, in a throwaway Pod, and produces that Secret.

#### 1. Enroll

Mint an enrollment token, put it in a Secret, and run the Pod below. The
`extract` sidecar shares an `emptyDir` with the agent, which is how the keys
file becomes readable at all — the agent's own container is distroless and has
no shell.

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: solidping-agent-enroll
spec:
  restartPolicy: Never
  securityContext:
    # distroless :nonroot runs as uid 65532. Without this fsGroup the shared
    # volume stays root-owned and the agent cannot write the 0600 keys file.
    fsGroup: 65532
  containers:
    - name: agent
      image: solidping.example.com/solidping:current
      env:
        - name: SP_NODE_ROLE
          value: agent
        - name: SP_AGENT_SERVER_URL
          value: https://solidping.example.com
        - name: SP_AGENT_ENROLLMENT_TOKEN
          valueFrom:
            secretKeyRef: { name: solidping-agent-enrollment, key: token }
      volumeMounts:
        - name: keys
          mountPath: /data
    - name: extract
      image: alpine:3.22
      command: ["sleep", "900"]
      volumeMounts:
        - name: keys
          mountPath: /data
  volumes:
    - name: keys
      emptyDir: {}
```

```bash
printf '%s' "$TOKEN" | kubectl create secret generic solidping-agent-enrollment \
  --from-file=token=/dev/stdin
kubectl apply -f agent-enroll-pod.yaml
kubectl logs solidping-agent-enroll -c agent | grep "agent enrolled"
```

#### 2. Capture the identity

Pipe it from the sidecar straight into its own Secret — never echo it into a
terminal or a shell history:

```bash
kubectl exec solidping-agent-enroll -c extract \
  -- sh -c "base64 /data/agent-keys.json | tr -d '\n'" \
  | kubectl create secret generic solidping-agent-keys --from-file=keys=/dev/stdin

kubectl delete pod solidping-agent-enroll
kubectl delete secret solidping-agent-enrollment
```

That Secret is now the **only** copy of the identity — back it up wherever you
keep secrets. Losing it means revoking the agent and enrolling a new one.

#### 3. Run

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: solidping-agent
spec:
  replicas: 1
  selector:
    matchLabels: { app: solidping-agent }
  template:
    metadata:
      labels: { app: solidping-agent }
    spec:
      securityContext:
        runAsNonRoot: true
      containers:
        - name: agent
          image: solidping.example.com/solidping:current
          # Pull on every restart: the server asks the agent to restart when
          # its version changes, and `current` then resolves to the new one.
          imagePullPolicy: Always
          env:
            - name: SP_NODE_ROLE
              value: agent
            - name: SP_AGENT_SERVER_URL
              value: https://solidping.example.com
            # Pins the worker identity across restarts.
            - name: SP_NODE_NAME
              value: dc1-agent
            # The whole identity — takes precedence over SP_AGENT_KEYS_FILE,
            # so no volume is needed.
            - name: SP_AGENT_KEYS
              valueFrom:
                secretKeyRef: { name: solidping-agent-keys, key: keys }
```

#### Monitor the cluster itself

An agent running in a cluster can watch its Deployments and list them for discovery, with the
service account of its own pod and no stored credentials: see
[From an agent in the cluster](./check-types.md#kubernetes-in-cluster).

#### High availability

Enroll several agents into the same location — each with its **own** identity
(own Secret) and one enrollment token each. They share the work through the same
lease mechanism cloud workers use — if one agent dies, its leases expire and a
sibling picks the checks up. Never point two pod replicas at the same keys
Secret: two agents presenting the same identity are indistinguishable to the
server, so give every replica its own.

Because the running agent keeps no local state, the Deployment needs no volume,
no `fsGroup`, and no `strategy: Recreate` — it can use the default rolling
update and be rescheduled onto any node freely.

## Knowing when an agent goes offline

Only you can restart an agent that runs on your machine, so SolidPing tells you
when one stops.

- **Online / Offline.** The Private Locations page shows each agent as online
  when it was seen in the last 5 minutes, and each location as online, degraded
  (some agents offline), offline or without agent.
- **A liveness monitor per location.** Creating a location also creates a check,
  `Private location: <name>`, that goes down when none of the location's agents
  is connected, and warns when some are not. It pages through your escalation
  policy and integrations like any check, can sit under a maintenance window
  during a planned agent upgrade, and does not count toward your check quota.
  See [Private Location Liveness](./check-types.md#private-location-liveness).
  You can disable or delete it; the page then shows **Liveness monitor off**
  with a button to turn it back on.
- **Connection events.** Each agent connection and disconnection is recorded in
  the [audit log](./audit-log.md), with the disconnect reason. The monitor's
  down result quotes the last one.

## Keeping agents up to date

Agents of v0.54 and later follow the server's version on their own (see
[Keeping agents on the server's version](#keeping-agents-on-the-servers-version)).
Older agents never restart on request, and agents installed from a moving tag do
not move on restart. SolidPing tells you when that happens:

- the **Private locations** page shows an "Some of your agents are out of date"
  banner;
- an `agent.outdated` event is added to your organization's events, and your
  owners and admins get one email per agent and per server version, once an
  agent is on an older build than the server and either predates automatic
  upgrades or has stayed behind for 72 hours.

The fix is the same everywhere. With Docker, run
`docker compose pull && docker compose up -d`, then switch the image to
`<your-server-host>/solidping:current` and add the pull timer described above.
With Kubernetes, set `imagePullPolicy: Always` and the image to
`<your-server-host>/solidping:current`. Agents pinned on purpose
(`SP_AGENT_IGNORE_VERSION_DRIFT=true`) and SolidPing's own cloud agents are never
reported.

### The "Outdated" badge

An agent that runs a version below the server's **minimum agent version**
(`0.54.0`), or that never reported its version, shows a red **Outdated** badge
in the agents table; its tooltip names the minimum. The badge is independent of
"Drifted" (a difference with the server's own version) and "Unsupported" (a
version the server no longer serves in full), and ranks between them:
Unsupported, then Outdated, then Pinned, then Drifted. Nothing is refused: the
agent keeps working, and logs an error on every connection saying it is below
the minimum.

An hourly job records since when each agent is outdated, adds one
`agent.outdated` event per agent and per minimum version, and, once an agent has
been outdated for 24 hours and was seen in the last 7 days, emails your owners
and admins a single message per organization listing every such agent. To
upgrade, follow the fix above: pull the latest image and restart the agent, or
install the latest binary. SolidPing's own cloud agents only get the badge.

## 4. Target the location from a check

The check form's region picker lists your private locations alongside the
cloud regions (badged **Private**). A check may target:

- **only private location(s)** — its secret fields (passwords, tokens) are
  stored *sealed-only*: encrypted to the location's active agents. The server
  cannot decrypt them after the write.
- **a mix of private and cloud regions** — secrets are dual-stored: the
  standard server-side envelope for cloud dispatch *plus* the sealed blob for
  your agents.

:::caution Enroll the agent first
Saving credentials on a check that targets **only** private locations requires
at least one active agent there — the write is rejected with a validation error
otherwise. There is no fallback: storing the secrets server-side "for now"
would break the sealed-only guarantee, and the check could not run anyway
without a blob its agents can open. Enroll the agent, then save the check.

(A **mixed** private+cloud check has no such restriction: the cloud side legitimately
needs the server-side envelope, so it saves normally and is flagged
*needs re-seal* until an agent exists.)
:::

### Crawl from a private location

A [website crawl](./check-types.md#website-crawl) can target one private
location: its agents fetch the pages, so an intranet, a staging site behind a
VPN or a site only reachable from your network can be crawled. The location
needs no live agent when you create the check. Agents older than v0.41 cannot
run crawls: the region picker disables a location whose agents report no crawl
support, with a hint to upgrade them. Each fetched URL counts against your
checks-per-minute limit, as from a cloud region.

### Scan the location's network

A location's agent can list the hosts of your network with a
[`lan-scan` check](./check-types.md#lan-scan), so SolidPing finds them and
suggests checks for them (see [Discovery](./discovery.md#lan-listings)). It is
off by default: the operator of the agent decides what may be scanned.

1. On the agent, set `SP_AGENT_DISCOVERY_ENABLED=true` and
   `SP_AGENT_DISCOVERY_CIDRS` to the prefixes it may probe:

   ```bash
   SP_AGENT_DISCOVERY_ENABLED=true
   SP_AGENT_DISCOVERY_CIDRS=10.0.0.0/8,192.168.0.0/16
   ```

   The list holds masked IPv4 prefixes. Loopback, `0.0.0.0`, link-local and
   multicast ranges are refused, and an invalid list stops the agent at
   startup. Restart the agent: the location's row in **Private locations** then
   shows a **Discovery** badge.
2. Open **Organization → Discovery → New listing check**, pick **LAN scan**,
   enter the CIDRs (they must sit inside the agent's list), and run the check
   from the location.
3. Review the suggestions of the check. Checks promoted from it run from the
   location.

*Since v0.73*, the check is down, with the reason, on an agent that was not
started with `SP_AGENT_DISCOVERY_ENABLED=true` or for a range outside
`SP_AGENT_DISCOVERY_CIDRS`, and its listing probes nothing. The server gives a
LAN listing only to an agent that reports both the discovery and the
check-discovery capabilities; an agent older than v0.73 is never chosen for
it. The agent bounds every page it lists: one chunk of 128 addresses, at most
64 concurrent probes, 1 second per probe, 32 ports and 10 minutes. The ranges
outside `SP_AGENT_DISCOVERY_CIDRS` are refused whatever the server asks for.

Adding the `discovery` key, or asking **Discover now**, needs an admin
membership of the organization and is not available while impersonating. See
[Discovery](./discovery.md#lan-listings) for the SaaS daily address quota.

### Updating a sealed check's configuration

Sealed-only credentials are invisible to the server, which shapes how `PATCH`
behaves:

- **Secrets absent from the request** — the existing sealed blob is kept
  **exactly as-is**. The server cannot decrypt it, so it cannot merge a partial
  change into it; leaving it untouched is the only safe option. Non-secret
  fields (URL, headers, period…) update normally.
- **Secrets present in the request** — the whole blob is replaced by a fresh
  one sealed to the location's currently-active agents.

So there is no way to change *one* secret field of a sealed-only check while
leaving the others alone: re-send every secret the check needs, or none of
them. (This is a property of the encryption, not a limitation of the API — the
same is true of any zero-knowledge store.)

### Re-sealing

The sealed blob names the exact agents it was encrypted to, so agent
membership changes matter:

- **A new agent joins the location** — mixed-mode checks are re-sealed
  automatically. Sealed-only checks can't be (the server can't read them):
  they are flagged **needs re-seal** — as `needsReseal: true` on the check's
  API detail response and as a warning banner on the check's page in the
  dashboard — and the new agent reports a clear job error (*"credentials not
  sealed for this agent — re-save the check's credentials"*). Re-saving the
  check's credentials fixes it.
- **An agent is revoked** — it loses access immediately (its live connection
  is closed and reconnects get 403), and mixed-mode checks are re-sealed
  without it. **Honest caveat:** a revoked agent already saw the credentials
  that were sealed to it while it was active — treat them as exposed and
  rotate them.

### Rotating an agent's sealing key

Each agent seals with its own key, generated at enrollment. You can replace it
at any time without re-enrolling the agent:

- **From the dashboard** — on **Organization → Private locations** (or the
  agent's page), use **Rotate key** on the agent and confirm. The agent must be
  connected and keep its identity in a writable keys file
  (`SP_AGENT_KEYS_FILE`, the default). The button is disabled, with the reason,
  for an agent that cannot rotate on its own.
- **From the command line** — for an agent whose identity is pinned with
  `SP_AGENT_KEYS` (a Kubernetes secret, say), run:

  ```bash
  SP_AGENT_KEYS=... solidping agent keys rotate
  # or, for a keys file:
  solidping agent keys rotate --file /data/agent-keys.json
  ```

  It adds a new sealing key on top of the identity, offline, and prints the new
  `SP_AGENT_KEYS` value (or rewrites the file). Store it, restart the agent: it
  registers the new key at its next connection.

Either way the agent saves the new key **before** telling the server, then
proves it holds both the old and the new key. The server switches to the new
key and the agent re-wraps every sealed secret that still lists the old one
(a peer re-wrap, as in [Re-sealing](#re-sealing)). In a location with a single
agent the re-wrapped secret is stored directly; with several agents a second
agent confirms it. The agent keeps its old key until nothing uses it any more,
then drops it. A crash at any point is safe: the agent completes the rotation
when it reconnects. Each rotation writes an `agent.sealing_key_rotated` event.

**Honest caveat:** a rotation re-seals the stored secrets; it does not protect
copies of the old sealed blobs someone may already hold. If you rotate because
a key leaked, **change the credentials too**.

### Post-quantum sealing keys

Sealed secrets were addressed to classic age X25519 keys. Someone who copies
sealed blobs today (a database dump, a backup) could open them the day X25519
is broken. Since 0.62.0, every new key is **hybrid**: ML-KEM-768 + X25519
(public keys `age1pq1…`, 1,959 characters; secrets `AGE-SECRET-KEY-PQ-1…`).
0.62.0 is also the minimum agent version.

- **New agents** generate a hybrid key. The server refuses to enroll an older
  binary that sends a classic key (`SEALING_KEY_CLASSIC`, with the version to
  install). Agents already enrolled keep reconnecting.
- **Existing agents** with a writable keys file convert on their own at their
  next connection: they add a hybrid key and register it (an
  `agent.sealing_key_rotated` event with trigger `conversion`).
- **Agents whose keys come from `SP_AGENT_KEYS`** cannot save a new key. They
  log an error at each start, and the dashboard shows **Key update needed**.
  Run `solidping agent keys rotate` (see above), deploy the new
  `SP_AGENT_KEYS` value and restart the agent.

A location with a **key per agent** seals a secret to keys of one kind. While
one of its agents still has only a classic key, the location stays classic: a
converted agent's hybrid key waits, shown as **Waiting for the switch**. The
first hybrid key opens a **30-day window**. The location switches to hybrid keys
as soon as every agent has one, or at the end of the 30 days if at least one
agent converted. At the switch, the converted agents re-wrap every sealed
secret for the hybrid keys. An agent with no hybrid key by then is **out of
sync**: it keeps running the secrets that still list its old key, gets no new
ones, and catches up as soon as it registers a hybrid key. The organization's
admins are emailed 24 hours after the window opens, 7 days before the switch,
and at the switch if an agent is out of sync. The switch writes a
`private_region.sealing_switched` event, and each out-of-sync agent an
`agent.out_of_sync` one.

A location with a **shared region key** has no window: replace the key with a
new one (dashboard, or `solidping agent region-key generate`, which prints
hybrid keys). The dashboard shows **Region key in the old format** on a
classic one. Distribute the new key to the agents first: when an active agent
of the location does not report holding it, the server answers `409
REGION_KEY_NOT_DISTRIBUTED` with the list, and the dashboard asks before
setting it anyway (`force`). Agents holding the old key then re-wrap the
secrets sealed to it.

**Honest caveat:** re-sealing for post-quantum keys protects the secrets from
now on. It does not protect copies of the old classic blobs someone may
already hold: once the conversion is done, **change the credentials** if such a
copy may exist.

## Security model

| Property | Mechanism |
|---|---|
| Agent can't read org data | The protocol is claim/result only (checks, and opt-in discovery and crawl tasks); enforced server-side |
| Agent can't claim foreign work | Claims are hard-scoped to the agent's org **and** exact region |
| No stealable agent credential | Ed25519 signature auth; DB stores public keys only |
| Enrollment can't be replayed | Single-use token, atomic consume, hash-only at rest |
| Server can't read sealed-only secrets | age multi-recipient encryption to agent keys (hybrid ML-KEM-768 + X25519) |
| Runaway agent can't flood | Per-org check-rate entitlement enforced at dispatch |

### Known limitations

Stated plainly, because a security feature's caveats matter more than its
marketing:

- **Reconnect replay protection is per-instance.** Each agent reconnect is
  signed over `method|requestURI|timestamp|nonce|sha256(body)`, and the server
  remembers recent
  nonces to reject replays. That memory is **local to the server instance that
  handled the connection**. If you run SolidPing as multiple replicas behind a
  load balancer, an attacker who captures a signed handshake could replay it
  against a *different* replica within the ±5-minute skew window and open one
  connection as that agent. The remaining guards still hold — the connection is
  still scoped to that agent's org and region, still can only claim/submit
  checks, and cannot decrypt any credential without the agent's X25519 private
  key, which never leaves the agent. Single-instance deployments are unaffected.
  A shared (e.g. Redis/Postgres-backed) nonce store would close the multi-replica
  gap; until then, prefer terminating agent connections on a single replica if
  this is in your threat model.
- **`jobs-available` hints reach every replica on PostgreSQL.** A check created
  through replica B nudges an agent connected to replica A: the event travels
  over PostgreSQL `NOTIFY`, which every replica listens to. On SQLite there is a
  single instance by construction. The hint is a latency optimization, not a
  correctness mechanism: the agent's regular check claim picks the work up
  regardless.
- **Worker tasks are claimed on a signal, never on a timer.** An agent claims a
  listing or a crawl only after the server sends it a `tasks-available`
  frame, so an idle agent sends no task claims at all. The server signals when a
  task is created, released or stepped back to pending, when a crawl is created,
  edited or run now, right after the agent connects when work is already
  waiting, and to every agent after its own PostgreSQL listener reconnected.
  Each replica also runs a watcher for the work that becomes claimable with time
  alone (a failed slice's retry delay, a dead agent's lease, a crawl's
  schedule): it sleeps until the next such deadline, at most one minute, and
  signals the agents connected to it. Work nobody takes (an organization with no
  agent connected) is signaled again every five minutes. Older agents ignore the
  frame and keep polling.
- **Revocation is not retroactive.** See the rotation caveat above — revoking an
  agent stops it from receiving *new* work and *future* credentials, but
  anything it already decrypted is already known to it.
- **Listings and crawls use the generic agent task routes.** A listing (and
  a crawl) is claimed through `/api/v1/agent/tasks/*`, with the same
  org-and-exact-region scoping as check claims.
- **A listing on a local socket follows the agent that runs it.** A check with
  [discovery from a check](./discovery.md#from-a-check) on lists with the
  agent that claims the listing, which needs the `check-discovery` capability
  (`SP_AGENT_CHECK_DISCOVERY_ENABLED`, on by default). A `docker` check on a
  local socket, in a location with two agents, lists the two hosts in turn.
  Give such a check a location with one agent.
  The Discovery section of the check form says it too: for a location none
  of whose agents reports the capability, it warns that the check will not
  list there until an agent is upgraded or allowed (*since v0.73*).
- **The allow-list bounds discovery only.** `SP_AGENT_DISCOVERY_CIDRS` limits
  what a LAN listing may probe. Checks and trace requests can already reach any host
  the agent routes to, so network filtering of the agent host is the real
  boundary.
- **Reverse DNS goes to the agent's resolver.** The names of live hosts are
  looked up by the agent, not by the server.
- **ICMP needs a privilege.** Liveness probes need `NET_RAW` or the
  `net.ipv4.ping_group_range` sysctl. Without them a LAN listing falls back to
  TCP-only liveness, and hosts that answer only ICMP are missed.
- **Task claims share the handshake replay window.** The per-replica replay
  window described above applies to task claims as well.
