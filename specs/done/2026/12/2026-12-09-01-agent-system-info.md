---
model: sonnet   # follows the runtime-report pattern of spec 2026-12-01-05 end to end
effort: medium
---

# Agents report their host's system info (OS, architecture, kernel), shown on the agents pages

GitHub Issue: https://github.com/fclairamb/solidping-business/issues/147

## Source

In-app report (2026-12-08), on the fleet agents page (`/d/orgs/<org>/server/agents`): an operator
wants to know what each agent runs on, such as its architecture, operating system and kernel
version. The reporter asks for this to ship as its own PR.

## Problem

Today an agent reports its build version (`Version`), whether it is pinned (`AutoUpgrade`), and since
spec 2026-12-01-05 where it runs (`Runtime`: kubernetes, docker, podman, binary), plus `SelfUpdated` /
`ImageVersion`. Nothing about the host:

- Wire: `server/internal/agents/protocol.go:193-245` (`ClientFrame`): no OS, arch or kernel field.
- Agent side: `server/internal/checkworker/backend/ws.go:1030` (`addRuntimeInfo`) puts the runtime
  report on the enroll and claim frames; `RuntimeInfo` (`ws.go:244`) is built in
  `server/internal/agentmode/agentmode.go:201`.
- Server side: `server/internal/handlers/agentws/runtime_info.go` (`runtimeReportOf`,
  `recordRuntimeInfo`) stores the report on the `workers` row, once per connection and on change.
- Storage: `server/internal/db/models/worker.go:64-70` (`agent_runtime`, `self_updated`,
  `image_version`, added by migration `046_v0_61_0` in both `postgres` and `sqlite`).
- API: `server/internal/handlers/agents/service.go:721-729` exposes `runtime` / `imageVersion` on the
  agent list (org view and `/api/v1/system/agents`), resolved from the worker row (`:881`).
- UI: `web/dash0/src/routes/orgs/$org/server.agents.tsx` (fleet table) and
  `organization.private-locations.index.tsx` (org view) show only the version cell.

So the data is neither collected, sent, stored, nor shown.

## Why a spec

- A DB migration: one new JSON column on `workers` (postgres and sqlite).
- An API change: new fields on the agent resources and in `server/internal/app/openapi/openapi.yaml`.
- A wire-protocol addition on the enroll/claim frames (backward compatible, but it touches agent and
  server).

## Proposal

1. **Collect on the agent** (new small package, e.g. `server/internal/sysinfo`):
   - `os`: `runtime.GOOS`; `arch`: `runtime.GOARCH`.
   - `kernel`: `uname -r` equivalent via `golang.org/x/sys/unix.Uname` on unix (release field);
     empty on Windows or on error.
   - `osName`: the distribution's `PRETTY_NAME` from `/etc/os-release` (fallback
     `/usr/lib/os-release`) on Linux; on macOS `sw_vers -productVersion` is NOT worth a subprocess:
     leave it empty. Inside a container this is the image's distro, which is still useful and
     honest (label it "OS", not "host OS").
   - `cpus`: `runtime.NumCPU()`.
   - Collected once at startup (it does not change for the life of the process), each string trimmed
     and capped (e.g. 128 chars).
2. **Wire**: add an optional `System *SystemInfo` (`json:"system,omitempty"`) to `ClientFrame`, sent
   with the runtime report (enroll frame and claims, same as `addRuntimeInfo`). Older agents omit it;
   older servers ignore it.
3. **Store**: migration `NNN_v0_xx_0` (postgres + sqlite, `.tx.up/.down`) adding one nullable JSON
   column on `workers`, `agent_system` (`jsonb` on postgres, `text` on sqlite), holding
   `{os, arch, kernel, osName, cpus}`. Record them in `recordRuntimeInfo` (extend `runtimeReport` so the
   "once per connection, again on change" dedup covers them). Validate server side: drop non-printable
   characters and cap lengths; an absent report leaves the row unchanged.
4. **API**: add `system: {os, arch, kernel, osName, cpus} | null` to the agent response in
   `handlers/agents/service.go` (both org and system list), and to `openapi.yaml`. `null` = never
   reported.
5. **UI**:
   - Fleet page (`server.agents.tsx`): a "System" column showing `linux/arm64` with a tooltip (or
     second muted line) for the OS name, kernel and CPU count; "unknown" when `null`.
     `data-testid="fleet-agent-system-<uid>"`.
   - Org private locations page: same compact cell.
   - i18n keys in every locale of `server` (and the org page's namespace).
6. **Tests**:
   - Go: `sysinfo` parsing of an `os-release` fixture; `runtimeReportOf` / `recordRuntimeInfo` store
     and dedup the system fields; service returns them; an old frame without `system` keeps `null`.
   - Vitest for the cell (known, partial, unknown); Playwright on the fleet page with a seeded agent.

## Open questions

1. **Which fields?** Recommended: os, arch, kernel, OS name, CPU count, Go version (all cheap, no
   subprocess, nothing identifying). Trade-off: hostname and total memory would also help operators,
   but the hostname can leak internal naming of a customer's network to a shared server; leave both
   out for now.
2. **Where to show it?** Recommended: both the fleet page and the org's private locations page, since
   org admins run their own agents. Trade-off: one more column on an already wide table; keep it
   compact (`os/arch`, details in the tooltip).

## Resolved open questions

1. Report os, arch, kernel, OS name, CPU count and Go version. Leave hostname and total memory out. (autopilot: recommended answer)
2. Show it on both the fleet agents page and the org's private locations page, as a compact `os/arch` column with the details in a tooltip. (autopilot: recommended answer)
3. Go version dropped on review (Florent, 2026-12-09): it is not reported, stored or shown.
4. Stored as one JSON column, `workers.agent_system`, not one column per field (Florent, 2026-12-09).

## Closing the issue

Cite `fclairamb/solidping-business#147` in the PR body (not `#147`, which points at this repo). The
issue was closed when this spec was written.
