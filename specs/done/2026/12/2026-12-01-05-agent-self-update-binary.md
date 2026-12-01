---
model: opus     # downloads and execs a binary (trust chain), crash-loop recovery, process replacement
effort: high
---

# A Docker agent asked to upgrade restarts on its old image: nothing pulls the new one

GitHub Issue: https://github.com/fclairamb/solidping/issues/1160

## Source

Filed by Florent (2026-12-01). On an `upgrade` frame (spec 2026-11-22-04) the agent drains, exits 0
and counts on its supervisor to start it on the new image. Only Kubernetes with
`imagePullPolicy: Always` pulls. Docker / Compose restart policies reuse the local image, so the agent
comes back on its old version and the server stops asking. The systemd `docker compose pull` timer
(docs, wizard since #1159) is the only workaround and few users set it up. The issue proposes that
the agent download the server's release binary, verify it and `exec` it in place (option A), with a
per-runtime default, a crash-loop guard and bounded disk use.

The report is right on the mechanism. One detail is stale: it says the server gives up after 3
requests; `maxUpgradeAttempts` is now `1` (`server/internal/handlers/agentws/upgrade.go:52`, issue
#1110), which makes self-update more needed, not less.

## Problem

- `server/internal/agentmode/agentmode.go:210` `runUntilUpgrade`: on `UpgradeRequested()` it cancels
  the worker loop, closes the socket and returns `nil`, so the process exits 0. There is no other
  upgrade path.
- `server/internal/checkworker/backend/ws_upgrade.go:32` `handleUpgradeRequest`: ignores the frame
  when pinned (`ignoreVersionDrift`) or when the target is not newer, otherwise closes
  `upgradeRequested`. It does not keep `frame.TargetVersion`, which a download needs.
- Pinning: `server/internal/config/config.go:3135`, `IgnoreVersionDrift = !SP_RUNS_IN_IMAGE`, overridden
  by `SP_AGENT_IGNORE_VERSION_DRIFT`. The image sets `SP_RUNS_IN_IMAGE=true` (`Dockerfile:165`), binary
  at `/app/solidping` (`Dockerfile:179`), distroless `nonroot`.
- Runtime detection exists only for logs: `server/internal/logsetup/logsetup.go:31` (markers
  `/.dockerenv`, `/run/.containerenv`) and `:54` (`KUBERNETES_SERVICE_HOST`), unexported.
- Release assets (checked with `gh release view`): `solidping-<os>-<arch>.gz` and
  `solidping-checksums.txt` exist, plus the `sp-*` CLI set. `.github/workflows/ci.yml:1719` shows how the
  `sp` checksums file is built; the `solidping-*` one follows the same pattern.
- The server already proxies GitHub-hosted blobs for the agent registry with a 307
  (`server/internal/agentregistry/registry.go:303`, routes `server/internal/app/agent_registry_routes.go:50`):
  the same pattern fits a binary download route.
- No `syscall.Exec` anywhere in `server/`.

## Why a spec

- A new API endpoint (binary / checksums download through the server) and a protocol change (runtime
  and self-update fields on the enroll / claim frame), shown in the dashboard.
- Correctness hinges on security (the agent downloads and runs code; checksum trust chain) and on
  process lifecycle (exec in place, crash-loop recovery).
- Well over 4 files / 150 lines: config, runtime detection, downloader, startup selection, crash
  counter, cleanup, server route, protocol, dashboard, docs.

## Proposal

Option A of the issue: download, verify, `syscall.Exec` in place. Options B (child process under PID
1) and C (status quo) are rejected for the reasons the issue gives.

### Runtime detection

New small package (e.g. `server/internal/runtimeenv`) exporting `Detect() Runtime` with values
`kubernetes`, `podman`, `docker`, `binary`, Kubernetes checked first. Move the checks out of
`logsetup` and make `logsetup` use it (no behaviour change there). Injectable env / stat for tests.

### Config

- `SP_AGENT_SELF_UPDATE=auto|true|false` (default `auto`): `auto` means self-update on `docker` and
  `podman`, exit-and-restart on `kubernetes`, nothing on `binary` (pinned already).
- `SP_AGENT_UPDATE_DIR` (default `/tmp`).
- Self-update never applies when `IgnoreVersionDrift` is true, nor on a dev build
  (`version.Get()` not a release semver). Register both in `config/envvars.go` and the docs' env table.

### On an `upgrade` frame

`handleUpgradeRequest` keeps `frame.TargetVersion`. In `runUntilUpgrade`, when self-update applies:

1. Download `solidping-linux-<GOARCH>.gz` for the target version through the server, gunzip into
   `<dir>/solidping-<version>.tmp`, verify sha256 against the server-served `solidping-checksums.txt`,
   `chmod 0755`, rename to `<dir>/solidping-<version>`. The download can run while the worker drains.
2. Drain and close the socket as today.
3. Write the boot counter, clean `<dir>` (below), then `syscall.Exec(newBinary, os.Args, os.Environ())`.

Any failure (download, checksum, write, `noexec`, read-only FS, exec error) logs a warning and falls
back to today's exit 0. Probe executability once (write + exec of the downloaded file fails cleanly
with `EACCES` on `noexec`, which is the fallback trigger).

### Server download route

`GET /api/v1/agents/releases/{version}/{asset}` (asset limited to `solidping-linux-{amd64,arm64,riscv64}.gz`
and `solidping-checksums.txt`, version a strict semver), authenticated with the agent's credentials,
answering a 307 to `https://github.com/fclairamb/solidping/releases/download/v<version>/<asset>`, like
the registry's `blobs/` route. Exact path and auth to align with the existing agent endpoints; OpenAPI
updated. The agent follows the redirect.

### Startup selection

Before anything else in agent mode, when self-update applies: list `<dir>/solidping-<semver>`, pick
the highest version newer than the running one whose boot counter is below 2, clean up, increment its
counter, and exec it. A binary whose counter reached 2 is deleted and the next one is tried; with none
left the agent runs the image's binary. The running (new) binary resets its counter once it receives
`enrolled` from the server. Kubernetes in `auto` never runs a downloaded binary.

Loop guard: an exec'd binary must not exec again into the same or an older version (compare with its
own version; pass the image's version in `SP_AGENT_IMAGE_VERSION` on the first exec so it survives).

### Cleanup

Before every exec: delete every `solidping-*.tmp`, keep only the two highest `solidping-<version>`
(the one about to run and the previous one), delete the rest and their counter files.

### Visibility

Enroll / claim frame (`server/internal/agents/protocol.go`) gains `runtime` (`kubernetes|docker|podman|binary`),
`selfUpdated bool` and `imageVersion`. Store them with the worker (existing JSON/metadata column if
there is one; otherwise this needs a migration, to decide while implementing), show "self-updated,
image vX" next to the version in `web/dash0/src/components/shared/agent-version.tsx`, and, when an agent
asked to upgrade came back on the same version, the runtime-specific fix (pull the image, set
`imagePullPolicy: Always`, or enable self-update).

### Tests

Runtime detection; startup selection (newer / older / same / crashed binaries); checksum match and
mismatch; cleanup (two highest kept, `.tmp` removed); crash counter (dropped after 2, fallback to the
image); fallback to exit 0 on a read-only or non-exec dir; pinned agent never downloads; Kubernetes
`auto` never downloads, `true` does; the server route's 307 and its input validation. Exec itself
behind an interface so tests don't replace the test process.

### Docs

Agent docs: the per-runtime table, the two variables, the known limit (only the binary updates; the
base image stays old until the container is recreated, pulling stays the recommended path).

## Open questions

1. **Auth on the download route.** Recommended: require the agent's credentials (same as the WS
   handshake), so the route is not an open GitHub redirector. Trade-off: anonymous would be simpler
   and the assets are public anyway.
2. **Where to store runtime / self-update info.** Recommended: in the worker's existing metadata if
   it has a free-form column, to avoid a migration. Trade-off: a dedicated column is queryable.

## Resolved open questions

1. **Auth on the download route:** require the agent's credentials, the same as the WS handshake, so the route is not an open GitHub redirector. (autopilot: recommended answer)
2. **Runtime / self-update info:** store it in the worker's existing free-form metadata column if there is one, to avoid a migration; add a column only if no such field exists. (autopilot: recommended answer)

## Closing the issue

This spec closes #1160. The implementing PR body **must** carry `Closes #1160` so the squash-merge
closes it. When the spec is archived to `specs/done/`, verify the issue is closed and, if the merge did
not close it, close it by hand:

    gh issue close 1160 --comment "Implemented by <PR or commit>; spec: <archived spec path>"
