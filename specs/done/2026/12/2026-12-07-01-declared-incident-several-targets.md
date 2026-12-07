---
model: opus
effort: high
---

# A declared incident can only name one check or one group, so one outage becomes several incidents

GitHub Issue: https://github.com/fclairamb/solidping/issues/1272

## Source

Issue #1272, from a user's answer in #1263: status page incidents can name several
components since v0.63.0 (#1210), internal incidents cannot. The issue left one question
open (what happens to the automatic incidents of the covered checks); it is settled in
`## Decisions`.

This spec is the backend and the API. The dashboard is spec `2026-12-07-02`.

## Problem

- A declared incident stores its target on the incident row: `incidents.check_uid` and
  `incidents.check_group_uid`, one of each at most
  (`server/internal/handlers/incidents/declare.go`, `resolveDeclaredTarget`;
  `DeclareIncidentBody` in `handler.go` has `check` and `checkGroup`, both single).
- Everything downstream reads that single check: the channel fan-out
  (`routeLifecycleNotifications` and `queueNotifications` in `service.go`), the escalation
  policy (`jobtypes.LoadIncidentCheck`, then `jobtypes.ResolveEscalationPolicyUID`), the
  comment fan-out (`commentFanoutConnections`) and auto-publish (`publishOpened`, called
  only when there is a check).
- The check pipeline ignores declared incidents (`FindActiveIncidentByCheckUID` filters on
  `source = check`). A check that fails while a declared incident names it opens its own
  incident and pages, as if nobody had declared anything.
- `uq_active_group_incident` allows one active incident per check group, so two declared
  incidents cannot name the same group, and one incident cannot name two groups.

An outage that hits five checks is therefore five automatic incidents, five pages, and at
best a sixth incident declared by hand that is linked to none of them.

## Why a spec

- A DB migration (new table, both dialects).
- New request and response fields on the incident endpoints: an OpenAPI change.
- It touches the check pipeline's incident-open path, where a mistake silences a page.
- Concurrency: a target can be added while a covered check's result is being processed.

## Decisions

1. **Automatic incidents attach to the declared one and stop paging.** A covered check
   that fails still gets its own incident (history and uptime are unchanged), with
   `caused_by_incident_uid` set to the declared incident and `paging_suppressed = true`.
   This is the dependency rollup (`rollup.go`, `wiki/features/check-dependencies.md`)
   with a person as the root cause instead of a parent check.
2. **Automatic incidents already open are attached too**, when the incident is declared
   or when a target is added: the forward mirror, like `rollUpExistingChildren`. They have
   already paged; attaching them stops their reminders and further escalation steps.
3. **When the declared incident resolves, its children are re-evaluated** exactly like
   rollup children (`reEvaluateRollupChildren`): a check that recovered is detached
   silently, a check still failing pages then.
4. **This applies to every declared incident with a target, including one with a single
   check.** That changes today's behaviour for single-check declared incidents, on
   purpose: one rule, whatever the number of targets.
5. **Notifications go to the union of the covered checks' channels**, deduplicated. A
   group target contributes its member checks' channels. With no channel at all, the
   org's default channels (`declaredChannels`, as today for an incident without a check).
6. **Escalation**: with exactly one target, as today. With several, the org's default
   policy, through the stand-in check of `models.DeclaredIncidentCheck` with no group.
   Never "the first target's policy".
7. **A group target is live.** The row stores the group; its member checks are resolved
   when they are needed, so a check added to the group later is covered.
8. **Targets can be added and removed while the incident is open**, never after it is
   resolved. Each change writes one timeline event.
9. **No auto-publish with several targets.** `publishOpened` keeps running only for a
   declared incident with exactly one check target. Publishing a multi-target incident is
   a person's action (spec `2026-12-07-02` prefills the form).
10. **A deleted check or group is removed from the targets of open incidents**, in the
    transaction of its delete; the incident stays open, even with no target left. Resolved incidents
    keep their rows. Disabling a check changes nothing.
11. **Dependency rollup wins over coverage.** When an automatic incident already has a
    rollup parent, it keeps it. Coverage only attaches an incident with no cause.

Out of scope: Slack, Discord and Teams declare commands (they keep one optional check),
MCP tools, the manifest, a per-target impact or note, degraded and SLO burn incidents
(never attached, like in rollup), merging the automatic incidents into the declared one.

## Proposal

One commit per numbered step, each with its tests.

### 1. Table `incident_targets`

Append a `SECTION: incident-targets` to the current unreleased migration of both engines.
`050_v0_64_0` shipped in v0.65.0 and is frozen. `051_v0_66_0` (status page aggregates) reached main first, so this lives in
`052_v0_66_0.tx.up.sql` and its down (`wiki/conventions/migrations.md`).

```sql
-- One row per check or check group a declared incident covers. A group row
-- covers the group's checks live. Rows are inserted and deleted, never
-- updated. Additive only and re-runnable.
create table if not exists incident_targets (
  uid              uuid primary key default gen_random_uuid(),
  organization_uid uuid not null references organizations(uid) on delete cascade,
  incident_uid     uuid not null references incidents(uid) on delete cascade,
  check_uid        uuid references checks(uid) on delete cascade,
  check_group_uid  uuid references check_groups(uid) on delete cascade,
  created_at       timestamptz not null default now(),
  created_by_uid   uuid references users(uid) on delete set null,
  constraint incident_targets_one_target
    check ((check_uid is null) <> (check_group_uid is null))
);
comment on table incident_targets is 'Checks and check groups a declared incident covers (issue #1272). Exactly one of check_uid / check_group_uid is set.';
comment on column incident_targets.organization_uid is 'Owning organization.';
comment on column incident_targets.incident_uid is 'Declared incident that covers the target.';
comment on column incident_targets.check_uid is 'Check covered. NULL when the row targets a group.';
comment on column incident_targets.check_group_uid is 'Check group covered (all its checks, resolved live). NULL when the row targets one check.';
comment on column incident_targets.created_by_uid is 'User who added the target; NULL for a caller without a user.';
create unique index if not exists uq_incident_targets_check
  on incident_targets (incident_uid, check_uid) where check_uid is not null;
create unique index if not exists uq_incident_targets_group
  on incident_targets (incident_uid, check_group_uid) where check_group_uid is not null;
create index if not exists incident_targets_check_idx
  on incident_targets (check_uid) where check_uid is not null;
create index if not exists incident_targets_group_idx
  on incident_targets (check_group_uid) where check_group_uid is not null;
```

SQLite twin: `text` for the uuid and timestamp columns, `default (datetime('now'))`, no
`gen_random_uuid()` (the model sets the uid), no comments. No `updated_at`: the table is
append-only in the sense of the conventions.

Backfill in the same section: one row per existing declared incident (`source =
'declared'`, open or resolved) for its `check_uid` and one for its `check_group_uid`, when
set and when the referenced row still exists. Re-runnable (`where not exists`).

Model `models.IncidentTarget`, and on `db.Service` (both engines):
`ListIncidentTargets(incidentUID)`, `ListIncidentTargetsByIncidentUIDs`,
`AddIncidentTargets`, `RemoveIncidentTarget`, and
`FindCoveringDeclaredIncident(orgUID, checkUID, checkGroupUID)`: the oldest active,
non-deleted declared incident with a target row on that check or on its group.

### 2. Declare with several targets

- `DeclareIncidentBody` and `DeclareIncidentRequest` gain `checks` and `checkGroups`
  (lists of UIDs or slugs). `check` and `checkGroup` stay and are merged into the lists.
  Duplicates are dropped. At most 50 targets in total, else `VALIDATION_ERROR`.
- An unknown check or group is refused as today (`ErrDeclareCheckNotFound`,
  `ErrDeclareGroupNotFound`), and nothing is created.
- The incident and its target rows are written in one transaction.
- Legacy columns: with exactly one check and no group, `incidents.check_uid` is set as
  today. `incidents.check_group_uid` is **no longer written** for a declared incident:
  the target row carries the group. That removes `ErrDeclareGroupBusy` and its 409 for
  new incidents (the unique index stays, for the historical group incidents).
  Every reader of `check_group_uid` on a declared incident (`DeclaredIncidentCheck`,
  the response enrichment, `commentFanoutConnections`) moves to the target rows.
- `incident.created` payload gains `targets` (`[{checkUid|checkGroupUid, name}]`).

### 3. Targets in the API

- `IncidentResponse` gains `targets`: `[{ "checkUid", "checkSlug", "checkName" }]` or
  `[{ "checkGroupUid", "checkGroupSlug", "checkGroupName" }]`. Present on every declared
  incident, absent on the others. Loaded in batch on list endpoints (no N+1).
- `GET /api/v1/orgs/{org}/incidents?checkUid=` also returns declared incidents that cover
  that check, directly or through its group, so they appear on the check's page.
- `POST /api/v1/orgs/{org}/incidents/{uid}/targets` with `{ "checks": [], "checkGroups": [] }`
  adds targets. `DELETE /api/v1/orgs/{org}/incidents/{uid}/targets/{targetUid}` removes
  one. Both need org write, both answer `CONFLICT` on a resolved incident and
  `VALIDATION_ERROR` on an incident that is not declared. Adding an existing target is a
  no-op, not an error.
- New event `incident.targets_changed` (payload: `added`, `removed`, `actorUid`), listed
  in the "no notification" case of the event switch in `service.go`, shown on the
  timeline.
- `openapi.yaml` updated; the SDK repositories regenerate on their own schedule.

### 4. Coverage in the incident pipeline

- On incident open and reopen (where `applyRollup` is called): when the incident is of
  kind `check`, source `check`, and `applyRollup` found no parent, look up
  `FindCoveringDeclaredIncident`. When one exists, set `caused_by_incident_uid` and
  `paging_suppressed` and log at INFO like `applyRollup` does.
- On declare and on target add: attach the active automatic incidents of the covered
  checks that have no cause yet, through the guarded update of
  `AttachIncidentToRollupParent` (only the call that flips the row emits
  `incident.rolled_up`).
- On declared incident resolve: `reEvaluateRollupChildren` already keys on
  `caused_by_incident_uid`. Verify it runs on the manual resolve path of a declared
  incident and add the call if it does not.
- On target removal: re-evaluate only the children whose check is no longer covered.
- Race: a result processed while a target is being added may open an unsuppressed
  incident. The attach on add runs after the target rows commit, so either the open path
  sees the row or the attach sees the incident. A test pins both orders.

### 5. Notifications and escalation

- `routeLifecycleNotifications`, `commentFanoutConnections` and the reminder path resolve
  the channels of a declared incident from its targets (Decision 5), in one helper that
  replaces the three current branches.
- `LoadIncidentCheck`: exactly one check target returns that check (as today through
  `check_uid`); anything else returns the stand-in, with `CheckGroupUID` set only when
  the single target is a group (Decision 6).
- Notification bodies (email, Slack, Telegram, webhook payload) list the covered targets
  by name, at most 10 then "and N more". The webhook payload carries the full `targets`.

### 6. Check and group deletion

`DeleteCheck` (both engines) deletes the `incident_targets` rows of that check on active
incidents, in its transaction (Decision 10), and writes `incident.targets_changed` on
each. Check groups are soft-deleted too (`check_groups.deleted_at`), so the foreign key
cascade does not fire: the group delete path does the same for the group's rows.

### 7. Docs

`web/docs/docs/features/incidents.md` (declared incidents: several targets, what happens
to the checks' own incidents), `wiki/features/check-dependencies.md` (coverage as a second
source of rollup, and its precedence), `CHANGELOG.md` per `wiki/conventions/changelog.md`,
including the behaviour change of Decision 4.

## Tests

Backend, on SQLite and Postgres:

- Declare on two checks and one group: three target rows, `check_uid` empty, response
  lists the three.
- Declare with the legacy `check` only: one row, `check_uid` set, same response as before
  plus `targets`.
- A covered check fails: its incident opens suppressed, caused by the declared one, and
  no notification job is queued. Positive control: an uncovered check failing in the same
  test queues one.
- A check added to a covered group after the declaration is covered.
- An automatic incident open before the declaration is attached, and its pending
  escalation step does not fire.
- Resolve the declared incident: a recovered child is detached silently, a failing child
  pages.
- Dependency rollup parent present: the child keeps it (Decision 11).
- Channel union: two checks with one shared and one distinct channel queue three jobs,
  not four; no channel at all falls back to the org defaults.
- Add and remove targets: events written, refused on a resolved incident and on a
  non-declared one.
- Delete a covered check: row gone, incident still open, event written.
- The add-target race, both orders.
- Migration: the backfill creates the rows of an existing declared incident, twice in a
  row without duplicates. `make test-upgrade` passes.

## Done when

- `POST /incidents` with three targets creates one incident that lists them, and the
  failures of those checks while it is open page nobody.
- Resolving it pages for what is still down.
- Single-target declarations keep working with the old request fields.
- `make lint`, `make test`; `make test-postgres` in CI.

## Closing the issue

This spec and `2026-12-07-02` close #1272 together. The PR that delivers the second one
carries `Closes #1272`; a PR that delivers only this one carries `Refs #1272`.
