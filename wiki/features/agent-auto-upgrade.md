# Agent auto-upgrade

Spec `2026-11-22-04`. Private-location and system agents follow the server's
version: the server asks a drifted agent to restart, and the agent's image
reference, `<server-host>/solidping:current`, is served by the server itself and
resolves to the server's version. Version reporting and the drift badge are in
[deported-agents.md](deported-agents.md) (*Build version*).

## Rolling upgrade

A connected agent whose reported version is older than the server's
(`agents.VersionOlder`, a semver compare; neither side a `dev` or unparsable
build) gets an `upgrade` frame (`MsgTypeUpgrade`, carries
`targetVersion`). Unsolicited and uncorrelated like `upload-request`: an agent
that predates it drops it in its read pump's default case.

- **Agent side** (`checkworker/backend/ws_upgrade.go`, `agentmode.runUntilUpgrade`):
  the backend closes `UpgradeRequested()`, agent mode cancels the worker loop
  (the fetcher stops claiming; runners finish the job they hold, its result is
  submitted on the `saveCtx` fallback, bounded by the job's timeout), closes the
  socket and `Run` returns nil: exit 0. Leases of jobs claimed but not started
  are freed by the next process's new boot ID (spec 2026-11-14-03).
- **One agent per region at a time, across replicas**
  (`handlers/agentws/upgrade.go`, migration `040_v0_54_0`):
  `agent_upgrade_slots` holds one row per region key (`<org uid>|<region>` or
  `system|<region>`: an org region is org-relative), taken with an insert or a
  compare-and-swap on `generation`; `agent_upgrade_candidates` lists the drifted
  agents whose connection refreshes `seen_at` every 30 s (stale after 3
  intervals) with their `attempts` for that target. Next in line: fewest
  attempts, then oldest row, so a timed-out agent is not retried before the
  others. All time comparisons happen in Go (SQLite stores times as text).
- **Release**: an agent reporting the server's version (enroll frame or first
  claim) releases its slot and drops its candidate row, logged at INFO. Timeout
  10 min: the next contender logs a WARN naming the agent that did not come
  back (with the slot's `deadline`, since the expiry is only seen when an agent
  next contends, and `next_agent`), then takes the slot. A region whose only
  agent is upgraded is logged at INFO.
- **One request per version** (`maxUpgradeAttempts = 1`, issue #1110): an
  agent that reconnects still drifted while it holds the slot restarted on its
  old image (a pinned tag, a restart policy that reuses the local image,
  `imagePullPolicy: IfNotPresent`). `releaseFailedUpgrade` frees the slot at
  once (WARN `came back on its old version`), so the next agent is asked
  without waiting for the timeout, and that agent is not asked again for this
  server version. The container cannot see the image reference it was started
  from, so this is how the server tells `:current` from a pinned tag.
- **Newer agents** (issue #1110): an agent ahead of its server is never asked.
  It used to be, on a plain `!=`: a restart cannot take it back, so it exited
  for nothing on every request, and for good under a supervisor that
  does not restart a clean exit. `noteAgentVersion` withdraws it from the
  rollout (`withdrawFromUpgrade`, INFO `agent is newer than this server`). The
  agent side checks too (`handleUpgradeRequest`): it drains only for a
  `targetVersion` strictly newer than its own, since older servers still send
  the frame on any difference.
- **Opt-out**: `SP_AGENTS_AUTO_UPGRADE=false` (server config only, no per-org
  setting; system agents follow the same path).
- **Agent-side pin**: `SP_AGENT_IGNORE_VERSION_DRIFT=true` on the agent, the
  default when `SP_RUNS_IN_IMAGE` (set by the `Dockerfile`) is absent: a binary
  cannot upgrade by restarting, and exit 0 under `Restart=on-failure` stops it
  for good (issue #1110)
  (`config.AgentConfig.IgnoreVersionDrift`). The agent sends `autoUpgrade: false`
  on its enroll and claim frames (`ClientFrame.AutoUpgrade`, a `*bool`;
  `ClientFrame.VersionPinned()`), and ignores any `upgrade` frame
  (`backend/ws_upgrade.go`, one INFO). The server (`noteAgentVersion`) never
  registers a pinned agent as a candidate and its tick never sends it a frame;
  when it was asked before being pinned, `withdrawFromUpgrade` releases its
  slot and deletes its candidate row, so the next agent is asked at once rather
  than after the 10 min timeout. The drift WARN stays. The pin is stored in
  `workers.version_pinned` (refreshed on each connection's first report) and
  exposed as `versionPinned` on the agent lists; dash0 shows a "Pinned" label
  next to "Drifted" (`AgentVersionCell`, test id `<cell>-pinned`).
- **Agents older than the rolling upgrade** (v0.53 and before) send no
  `autoUpgrade` field (`ClientFrame.PredatesAutoUpgrade()`) and do not know the
  `upgrade` frame. The server treats them like pinned agents in the rollout (no
  frame, no slot, `withdrawFromUpgrade`) and logs once per connection at INFO
  `agent predates auto-upgrade: upgrade it by hand`. They are not recorded as
  pinned (`version_pinned` stays false): they keep the plain "Drifted" badge.
- **The image**: `<server-host>/solidping:current` from the read-only registry
  below, pulled again by kubelet with `imagePullPolicy: Always`. Docker restart
  policies reuse the local image: the docs ship a systemd timer running
  `docker compose pull && docker compose up -d`. Fly system agents restart on
  their deployed image, so they still need a `fly deploy` per server upgrade.
- **Self-update** (spec 2026-12-01-05, `internal/agentupdate`): on Docker and
  Podman (`SP_AGENT_SELF_UPDATE=auto`; `true` adds Kubernetes, `false` turns it
  off) the agent does not rely on its supervisor. `runUntilUpgrade` downloads
  `solidping-linux-<GOARCH>.gz` of the frame's `targetVersion`
  (`WSBackend.UpgradeTarget`) while the worker drains, through
  `GET /api/v1/agent/releases/{version}/{asset}` (`handlers/agentreleases`,
  agent signature, 307 to the GitHub release; the agent strips its `X-Sp-*`
  headers on the redirect), verifies the `.gz` sha256 against
  `solidping-checksums.txt`, gunzips it to `SP_AGENT_UPDATE_DIR/solidping-<v>`
  (default `agentupdate.DefaultDir`: `solidping-updates` next to the keys file,
  else the user cache dir, mode 0700; the directory must be the agent's and not
  group/world-writable), records the binary's sha256 in `solidping-<v>.sha256`
  and `syscall.Exec`s it with `SP_AGENT_IMAGE_VERSION` set. Any failure falls
  back to exit 0. At startup (`Updater.SelectAtStartup`) the highest downloaded
  binary newer than the running one, owned by the agent with a hash matching its
  `.sha256`, with a boot counter (`solidping-<v>.boots`)
  below 2 is exec'd; the counter is reset on the first connection
  (`WithOnConnected` → `MarkHealthy`). Cleanup keeps two binaries. Never for a
  pinned agent or a dev build (`agentupdate.Enabled`). Runtime detection is
  `internal/runtimeenv` (shared with `logsetup`). The enroll and claim frames
  carry `runtime`, `selfUpdated`, `imageVersion`, stored in
  `workers.agent_runtime / self_updated / image_version`; the agent lists add
  `upgradeIgnored` (an `agent_upgrade_candidates` row asked for a version the
  agent still does not run) and dash0 shows "self-updated, image vX" and the
  runtime-specific fix.

## Telling the customer an agent is out of date

Spec 2026-11-26-03. An agent that predates the rolling upgrade (no `autoUpgrade`
field in its frames) is never asked to restart, and an agent installed from a
moving tag does not move on restart either. The only signal used to be the amber
"Drifted" badge on Organization → Private locations. Now the org is told.

- **When**: an org agent connects (or claims, rechecked every 10 minutes per
  connection) and is either legacy, or has stayed drifted for 72 h since its
  first drifted report. Pinned agents (`autoUpgrade: false`), system agents (no
  org), dev builds and agents on the server's version are never reported.
- **State** (`workers`, migration `042_v0_56_0`): `version_drifted_since` is the
  first drifted report (cleared when the agent matches the server again);
  `outdated_notified_version` is the server version the org was last told about.
  The claim is one conditional `UPDATE`, so replicas racing on an agent write one
  notice. A server upgrade changes the version, so the agent is reported again.
- **Event**: `agent.outdated` (payload `agent`, `version`, `server_version`,
  `legacy`), picked up by the org's private Atom feed like any org event. Never
  pages.
- **Email**: `agent-outdated.html` to the org's owners and admins, with the Docker
  and Kubernetes fix and a link to Private locations
  (`server/internal/handlers/agentws/outdated.go`).
- **Banner**: Organization → Private locations shows `outdated-agents-banner` for
  any active, unpinned agent whose version differs from the server's.

## Agent image registry

`internal/agentregistry`, mounted by `app/agent_registry_routes.go` at the host
root (`/v2`, `/v2/`, `/v2/*`, own per-IP limiter at 300/min), never on a custom
status-page domain (`isCustomHostForbidden`). One repository, `solidping`:

- `GET|HEAD /v2/` answers 200 with `Docker-Distribution-API-Version: registry/2.0`.
- `manifests/<ref>`: `current` (the server's version, 404 `MANIFEST_UNKNOWN` on a
  dev build), a release tag (`1.2.3`, `1.2.3-rc.1`; anything else is refused
  before any upstream call) or a `sha256:` digest. Fetched from
  `ghcr.io/v2/fclairamb/solidping` with an anonymous token
  (`/token?scope=repository:fclairamb/solidping:pull`, no GitHub token needed),
  with a fixed `Accept` list (OCI index, Docker manifest list, both manifest
  types) so the answer is cacheable, and returned byte for byte with ghcr's
  `Content-Type` and `Docker-Content-Digest`. The body's sha256 must match the
  announced digest (and the asked digest), else 502. Cached by digest; a tag's
  resolution for 5 min. A network failure upstream is retried once after 500 ms.
  When the upstream still fails (anything but a 404), a tag resolved before is
  served from its last digest (release tags are immutable), with a WARN
  `upstream unavailable, serving the cached manifest`.
- `Registry.Run` (started with the server) fetches the index of the server's own
  version and its per-platform manifests at boot and every tag TTL, so `current`
  is answered from memory and survives a ghcr.io outage that starts after boot.
  This covers what kubelet does on every pod restart (`imagePullPolicy: Always`
  resolves the manifest, and pulls no layer when the digest is unchanged). The
  cache is in memory: a server that boots while ghcr.io is down has nothing to
  serve until it comes back.
- `blobs/<digest>`: 307 to the `Location` ghcr redirects to (signed
  `pkg-containers.githubusercontent.com` URL). Layers never transit the server;
  an upstream that does not redirect is a 502.
- Layers are not cached: they are pulled only on an install or an upgrade, from
  ghcr's CDN, so a ghcr.io outage still blocks those (not a restart).
- Other repository: 404 `NAME_UNKNOWN`. Upstream unreachable or 5xx with nothing
  cached: 502 `UNAVAILABLE`. No auth: the images are public.

**Prototype (2026-11-23, v0.53.0 binary on `localhost:4291`).** Both runtimes
accept the proxied manifest list and the blob 307 to ghcr's CDN:
`docker pull localhost:4291/solidping:current` (Docker Desktop with the
containerd image store) and `ctr -n k8s.io images pull --local --plain-http
host.docker.internal:4291/solidping:current` (containerd's own resolver, the one
the CRI plugin and so kubelet use) both pulled the multi-arch index
`sha256:a02230ce…47f1`, the same digest ghcr serves for `0.53.0`. ghcr's
anonymous token and blob redirect work without a GitHub token.
