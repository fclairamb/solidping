---
model: sonnet
effort: high
---

# Agents below the minimum version are only logged: flag them and tell the org admins

GitHub Issue: https://github.com/fclairamb/solidping/issues/1177

Part A of three (A: this spec, B: `2026-12-02-05-agent-sealing-key-rotation.md`,
C: `2026-12-02-06-hybrid-sealing-keys-region-switch.md`). It is independent of sealing and is
implemented first. Part C raises the minimum version this spec introduces.

## Source

Issue #1177 (maintainer), part A. An agent older than v0.54 cannot auto-upgrade and the
server only writes a log line. The issue asks for a minimum agent version constant (initial
`0.54.0`), an `outdated` flag on the agent lists, an hourly job tracking `outdated_since`, an
`agent.outdated` event once per agent and per minimum version, one email per org (agents
outdated for 24 h and seen in the last 7 days), an agent-side error log, and an "Outdated"
badge in dash0. Nothing is refused in part A.

The issue is right that nothing reaches the admins for an agent that is merely old, but it
misses that two neighbouring mechanisms already exist (below). The spec reconciles them
rather than adding a third parallel one.

## Problem

What exists today:

- `MinSupportedAgentVersion = "0.41.0"` (`server/internal/agents/protocol.go:19-25`, spec
  2026-11-26-04). It is the **compatibility floor**, governed by
  `wiki/conventions/agent-compatibility.md`: raised only when a shim is removed, never past a
  release less than 30 days old (a changelog-date unit test enforces it). `0.54.0` was
  released 2026-11-23 (`CHANGELOG.md:159`), 9 days ago: raising this constant to `0.54.0`
  would fail that test and break the written rule.
- `VersionSupported` (`protocol.go:432`) treats an empty or unparsable version as supported;
  the issue wants a missing version to count as outdated.
- The agent lists expose `versionSupported` (`server/internal/handlers/agents/service.go:692-695`,
  filled at `:767` for the org list and `:915` for the server list); dash0 renders a red
  "Unsupported" badge (`web/dash0/src/components/shared/agent-version.tsx:55-57`, `:127`).
- The handler logs one WARN per connection below the floor
  (`server/internal/handlers/agentws/handler.go:927-930`).
- An `agent.outdated` event and a per-agent email already exist
  (`server/internal/handlers/agentws/outdated.go`, spec 2026-11-26-03, event type
  `server/internal/db/models/event.go:312-318`): sent when an agent predates auto-upgrade or
  has been drifted from the **server** version for 72 h, deduplicated per agent and per server
  version (`workers.outdated_notified_version`, `server/internal/db/models/worker.go:75-77`).
  It is triggered only from a live connection (`maybeNotifyOutdated`, `outdated.go:61`), so an
  agent that stopped connecting is never reported, and each agent produces its own email.
- The hello frames (`handler.go:289` on enrollment, `handler.go:1025` on reconnect) carry
  `serverVersion` but no minimum; the agent cannot tell it is below the minimum.

Comparison already uses `golang.org/x/mod/semver` (`protocol.go:437-460`).

## Why a spec

- A DB migration (`outdated_since` and the dedup columns).
- Changed API responses (agent lists, hello frame) and a new recurring job.
- An interaction with two shipped specs (2026-11-26-03, 2026-11-26-04) that needs a decision.

## Proposal

1. **Constant.** Add `MinAgentVersion = "0.54.0"` next to `MinSupportedAgentVersion` in
   `server/internal/agents/protocol.go`, with a comment: the version below which an agent is
   **outdated** (notified, badge), independent of the compatibility floor. A unit test asserts
   `MinAgentVersion >= MinSupportedAgentVersion`. Add `AgentOutdated(version string) bool`:
   - `dev` (use the existing `isDevBuild` rule, `handler.go`) is never outdated; when the
     **server** is a `dev` build, no agent is outdated either.
   - empty version: outdated.
   - valid semver below `MinAgentVersion`: outdated.
   - invalid non-empty version: not outdated (unknown).
2. **Hello.** Add `MinAgentVersion string json:"minAgentVersion,omitempty"` to `ServerFrame`
   (`protocol.go:270`) and fill it on both hellos (`handler.go:289`, `handler.go:1025`).
3. **Agent log.** In the agent's hello handling (`server/internal/checkworker/backend/ws.go`),
   when `minAgentVersion` is set and the agent's own version is below it (same comparison),
   log one ERROR with `agent_version` and `min_agent_version`. Never stop the agent.
4. **Storage.** One migration (Postgres and SQLite, `server/internal/db/{postgres,sqlite}/migrations`,
   next `NNN_vX_Y_Z.tx.up.sql` / `.down.sql`): on `workers`, next to `version_drifted_since`,
   add `outdated_since TIMESTAMP NULL` and `outdated_event_min_version TEXT NULL`; update
   `models.Worker` (`worker.go`). The per-org email dedup is an org parameter
   `agents.outdated_email_min_version` (the existing org-parameter store, as region keys use
   in `server/internal/sealing/sealing.go:29-33`).
5. **Hourly job** `agent_outdated_sweep` in `server/internal/jobs/jobtypes/` (follow an existing
   recurring job such as `job_agent_gc.go`). For every active, non-system, org-owned agent:
   - set `outdated_since = now` when `AgentOutdated(version)` and it is null; clear it when no
     longer outdated;
   - when outdated and `outdated_event_min_version != MinAgentVersion`: write `agent.outdated`
     (payload adds `min_version` and `reason: "below_minimum"`), then set the column;
   - per org: when at least one agent has `outdated_since <= now-24h` and
     `last_seen_at >= now-7d`, and the org parameter differs from `MinAgentVersion`, enqueue
     one email listing every such agent (name, region, version, minimum version) with the
     private locations link (`privateLocationsURL`, `outdated.go:250`), then set the parameter.
   Recipients and sending: the org owners and admins, as `customdomain/alert.go:115`
   (`mailDemoted`) and `outdated.go:149` do, in every deployment mode where email is
   configured. System agents: badge only, never an event or email.
6. **Existing per-agent drift email** (`outdated.go`): skip agents that are below
   `MinAgentVersion` (the digest of step 5 covers them). Drifted agents above the minimum keep
   the current 72 h notice. See Resolved open questions 2.
7. **Agent lists.** Add `outdated bool json:"outdated"` and `minVersion string json:"minVersion"`
   to the org and server agent items (`service.go:692` struct, filled at `:767` and `:915`).
   Update the OpenAPI document of these endpoints.
8. **dash0.** `AgentVersionCell` (`agent-version.tsx`) gets an `outdated` prop and state
   "Outdated" (amber-red, distinct from "Drifted" and "Pinned"), test id `<cell>-outdated`,
   tooltip naming the minimum version (`t("agentVersion.outdatedTooltip", { min })`, en + fr).
   Precedence: Unsupported > Outdated > Pinned > Drifted. Wire it in
   `organization.private-locations.index.tsx` and `server.agents.tsx`; add the state to
   `design-reference.tsx`.
9. **Docs.** The agent page of the docs says what "Outdated" means and how to upgrade.

## Tests

- `server/internal/agents/protocol_test.go`: `AgentOutdated` for below, equal, above, empty
  (outdated), `dev` (never), invalid (not outdated); the server `dev` build case; the
  `MinAgentVersion >= MinSupportedAgentVersion` invariant.
- Job test (`job_agent_outdated_sweep_test.go`): `outdated_since` set then cleared; event
  written once per agent and minimum version; email sent once per org, grouping two outdated
  agents of the same org; not sent before 24 h; not sent for an agent last seen 8 days ago;
  system agent gets no event or email; a second run sends nothing.
- `outdated_test.go`: a below-minimum agent no longer triggers the per-agent drift email.
- agentws hello test: `minAgentVersion` present on both hellos.
- `agent-version.test.tsx` and a Playwright test of the private locations page: the
  `-outdated` badge and its tooltip.

## To verify

- How `ws.go` reads the hello frame on the agent side, to place the ERROR log once per
  connection, not once per hello.
- The exact recurring-job registration pattern (schedule string, startup ensure) used by
  `job_agent_gc.go`.

## Resolved open questions

1. **One constant or two?** The issue asks for "one constant, the minimum agent version", but
   `MinSupportedAgentVersion` already exists with a 30-day rule that `0.54.0` breaks today.
   Keep both: `MinSupportedAgentVersion` stays the compatibility floor ("Unsupported"), the new
   `MinAgentVersion` is the notification threshold ("Outdated"), always at or above the floor.
   Trade-off: two names to keep apart, against silently breaking the written compatibility
   rule. (autopilot: recommended answer)
2. **Overlap with the per-agent drift email of spec 2026-11-26-03.** Keep it for drifted
   agents above the minimum and route below-minimum agents to the new per-org digest only, so
   an admin never gets two emails for the same agent. The event type `agent.outdated` is
   shared; the payload's `reason` (`below_minimum` vs the existing ones) tells them apart.
   (autopilot: recommended answer)
3. **Where `outdated_since` lives.** On `workers`, next to `version_drifted_since`, because the
   reported version lives there and the lists already join it. (autopilot: recommended answer)
4. **Missing version.** An agent that never reported a version counts as outdated, as the
   issue says, but only in the new flag; `versionSupported` keeps its current "unknown is
   supported" behaviour. (autopilot: recommended answer)

## Closing the issue

This spec does not close #1177 by itself: part C
(`2026-12-02-06-hybrid-sealing-keys-region-switch.md`) does. The implementing PR body
references it as `Part of #1177`.
