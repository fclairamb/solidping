---
model: opus
effort: high
---

# Status page incidents carry no per-component impact, so visitors cannot tell what is broken or how badly

GitHub Issue: https://github.com/fclairamb/solidping/issues/1119

## Source

Issue #1119 (filed by the maintainer, label `autopilot`) asks for per-component impact
levels on status page incidents (publications). Today a publication is one block: a state,
an optional severity badge, and a text. The issue wants:

1. Each public incident to list its components with an impact level.
2. The timeline to show each impact change ("API: major outage, now degraded performance").
3. Hand-written incidents to name components without a linked check incident.
4. The operator's declared impact to replace the live check status on the page while the
   incident is open.
5. The auto-publish pipeline to set impacts itself, never overwriting a person's.
6. Emails, webhooks, REST API and MCP tools to carry the components and their changes.

Out of scope, per the issue: uptime numbers (status pages, badges, SLOs, reports,
availability API) stay probe-measured; the `severity` badge is unchanged; maintenance stays
with maintenance windows; internal incidents, paging and escalation are untouched.

The issue includes mockups (public incidents list, public component list, dash0 publication
card with one impact select per component, dash0 update form with a timeline preview, the
legend with `partial_outage` in a new orange). Its two open questions are answered as the
mockups propose (see `## Decisions`).

The report is accurate: every gap it lists is confirmed in the code below.

## Problem

- **Affected components are not stored, only derived at read time.**
  `PublicationResponse.AffectedResources` (`server/internal/handlers/incidentpublications/service.go:246`)
  is filled by `affectedResourceNames` (`service.go:1567`), which returns `nil` as soon as
  `pub.IncidentUID == nil` (`service.go:1570`). A hand-written publication therefore never
  lists a component, and there is no field anywhere to say which component a person meant.
- **No impact level exists.** `CreatePublicationRequest` / `UpdatePublicationRequest` /
  `AppendUpdateRequest` (`service.go:275`, `:290`, `:301`) only carry title, state,
  severity, body and translations. `models.StatusUpdate`
  (`server/internal/db/models/status_update.go:41`) has no notion of a component change, so
  the timeline cannot show "now degraded".
- **The component list is the live check status, full stop.** The public component status
  comes from `publicCheckStatus` (`server/internal/handlers/statuspages/service.go:4831`)
  via `getCheckInfo` / `getGroupInfo` (`service.go:4862`, `:4902`), and the page roll-up
  from `models.RollupPageStatus` (`server/internal/db/models/page_status.go:62`), whose
  input `PageResourceStatus` (`page_status.go:25`) is a `CheckStatus` plus a maintenance
  flag. There is no hook for an operator override and no "partial" level:
  `PageStatus` (`page_status.go:14-18`) is operational / degraded / down / maintenance /
  unknown.
- **Automation has nowhere to write an impact.** `AutoPublish`
  (`server/internal/handlers/incidentpublications/policy.go:202`), `OnIncidentResolved` /
  `applyResolvePolicy` (`policy.go:322`, `:454`) and the group consolidation in
  `group.go` (`consolidateIntoSibling`, `noteAlsoAffecting`) only manage the publication
  row and its narrative updates. The only "a person touched it" guard is the
  publication-wide `human_touched_at` (`server/internal/db/models/incident_publication.go:166`),
  too coarse to protect one component's impact.
- **Subscribers and integrations have no component data.** `statusupdates.SubscriberUpdateEvent`
  (`server/internal/handlers/statusupdates/service.go:74`) and the publication webhooks
  (`server/internal/handlers/incidentpublications/webhooks.go:61`) carry the text only.

## Why a spec

- A DB migration (new table, both dialects).
- New request/response fields on the publication endpoints, the public incidents endpoint,
  the MCP tools and the webhooks: an OpenAPI change.
- Cross-cutting: auto-publish policy, status page roll-up, status0, dash0, subscriber
  emails, docs.
- Correctness hinges on concurrency: the automation and a person can both write the same
  component's impact; closing one open row and opening the next must not leave two open
  rows.
- Far over ~4 files / ~150 lines.

## Decisions

Both open questions of the issue are settled as its mockup proposes:

1. **The declared impact wins over the live check status** on the public component list
   and in the page roll-up, **while the publication is open** (not resolved). Once it is
   resolved, the component falls back to the live check status.
2. **The `severity` badge stays** as it is, next to the impacts, even when the entry has
   components.

## Proposal

Implement in the order below, one commit per numbered step, each with its tests, so a
reviewer can follow it and a partial run leaves a coherent branch.

### 1. Model and migration

- New fixed enum `models.ComponentImpact`: `operational`, `degraded_performance`,
  `partial_outage`, `major_outage` (worst last), with `IsValid()` and a `Rank()` used for
  comparisons. Not configurable.
- New table `incident_publication_impacts`, in the next migration pair of **both**
  dialects (`server/internal/db/postgres/migrations/` and `.../sqlite/migrations/`, after
  `049_v0_63_0`; follow the repo's numbering and `.tx.` convention, and the
  "compatible with the previous release" rule from #1209: additive only):

  | Column | Type | Meaning |
  |---|---|---|
  | `uid` | varchar(36) pk | |
  | `organization_uid` | not null | tenancy, like every org table |
  | `incident_publication_uid` | not null, FK, on delete cascade | the publication |
  | `status_page_resource_uid` | not null, FK, on delete cascade | the component (check or group resource of the publication's page) |
  | `impact` | not null | one of the four levels |
  | `started_at` | not null | |
  | `ended_at` | null | NULL = the current impact |
  | `status_update_uid` | null, FK, on delete set null | the timeline update that made the change |
  | `set_by_uid` | null | the user; NULL when the automation wrote it |

  Indexes: `(incident_publication_uid, ended_at)`, `(status_page_resource_uid, ended_at)`,
  and a **partial unique index** on `(incident_publication_uid, status_page_resource_uid)
  WHERE ended_at IS NULL` (both Postgres and SQLite support it): at most one open impact
  per component per publication, enforced by the database.
- No backfill. A publication without rows renders exactly as today.
- DB service methods (both dialects, `server/internal/db/service.go` interface):
  `ListPublicationImpacts(ctx, orgUID, pubUID)` (history, oldest first),
  `ListOpenImpactsForPage(ctx, orgUID, pageUID)` (open impacts of the page's
  non-resolved publications, for the component list), and
  `SetPublicationImpacts(ctx, orgUID, pubUID, changes []ImpactChange) ([]ImpactTransition, error)`
  which, **in one transaction**, closes the open row of each changed component and opens
  the new one (an `operational` change only closes the open row; a change to the same
  level is a no-op and produces no transition). Returns the `from → to` transitions
  actually applied. Add a `dbcontract` test for it, run on SQLite and Postgres.

### 2. API

- `PublicationResponse` (org and public projections): new
  `components: [{ resourceUid, name, impact, since, setBy? }]`, current open impacts only,
  `name` resolved to the PUBLIC display name the page already renders (reuse the
  resolution behind `affectedResourceNames`). `setBy` (user display name, or absent for
  the automation) is org-side only, never on the public projection.
  `affectedResources` stays for compatibility: when a publication has impact rows, it is
  the union of its current components' names and the derived names.
- `CreatePublicationRequest` and `UpdatePublicationRequest`: accept
  `components: [{ resourceUid, impact }]`. Each `resourceUid` must be a resource of the
  publication's page (404/422 with the repo's error codes otherwise; never leak another
  page's resource). Setting `operational` removes the component. A component set through
  these endpoints is stamped with `set_by_uid` = caller and also stamps
  `human_touched_at` like any other person's edit.
- `AppendUpdateRequest`: accepts the same `components`. One call = one status update plus
  its impact changes, in one transaction, the impact rows pointing at the new update
  (`status_update_uid`). An update with only impact changes and an empty body is allowed
  (the timeline renders the changes).
- `PublicationUpdateResponse`: new `componentChanges: [{ resourceUid, name, from, to }]`
  (`from` is `operational` when the component was not affected yet), built from the
  impact rows whose `status_update_uid` is that update.
- Resolving a publication (state → `resolved`, by hand or by `applyResolvePolicy`) closes
  every open impact in the same transaction; the resolving update records those
  transitions (`→ operational`).
- MCP tools (`server/internal/mcp/tools_incidentpublications.go`): same `components`
  input on create / update / append, same output fields. Update the tool descriptions.
- Outgoing webhooks (`webhooks.go`): add `components` and, for an update event,
  `componentChanges`.
- OpenAPI (`server/internal/app/openapi/openapi.yaml`): new `ComponentImpact` enum and the
  schemas above; regenerate `server/pkg/client/client_generated.go` and the docs API pages
  with the repo's usual commands.

### 3. Automation

In the auto-publish pipeline (`policy.go`, `group.go`, `jobtypes/job_incident_publish.go`):

| Event | Impact written on the page resource(s) covering the check |
|---|---|
| check down, publication created or joined | `major_outage` |
| degraded incident, on a page with `PublishDegraded` | `degraded_performance` |
| group resource, some members down | `partial_outage` |
| group resource, all members down | `major_outage` |
| component recovers (its incident resolves) | its open impact closes |

- Automation writes `set_by_uid = NULL` and threads the change on the machine-written
  update it already appends (with `TitleI18n`/`BodyI18n` as today).
- **Never overwrite a person's impact**: if the open row of a component has
  `set_by_uid IS NOT NULL`, the automation leaves that component alone, both on escalation
  and on recovery. Do the check and the write in the same transaction as
  `SetPublicationImpacts` (a conditional "only rows whose open impact is automatic"
  variant), so a person's edit racing the job is never clobbered.
- The publication still resolves under the page's `autoResolve` policy; with impacts, the
  "all clear" condition is "no open automatic impact left and no unresolved linked
  incident". A component still carrying a person's impact keeps the publication open under
  `if_untouched` (it is touched, by definition) and is closed with the rest on resolve.
- A group resource's level is recomputed from the member counts the status page already
  computes (`enrichResourceInfo` group counts, `statuspages/service.go:4752`); share that
  helper rather than recounting.

### 4. Status page component list and roll-up

- `computeStatusPageView` (`statuspages/service.go:2925`) loads the page's open impacts
  once (`ListOpenImpactsForPage`) and, for each resource with an open impact on a
  non-resolved publication, renders the **declared** impact instead of the live status
  (Decision 1). When several open publications cover the same resource, the worst impact
  wins.
- Public resource payload: keep `status` as the live value for compatibility, add
  `impact` (the declared level, absent when none). status0 renders `impact` when present.
- Roll-up: extend `PageResourceStatus` with an optional declared impact, and
  `RollupPageStatus` maps `degraded_performance → degraded`, `partial_outage → partial`,
  `major_outage → down`; add `PageStatusPartial = "partial"` between degraded and down,
  plus a `Partial` count in `PageStatusCounts` / `StatusCounts`. Check every consumer of
  `PageStatus` (badges, kiosk/TV mode, summary endpoint `computeStatusPageSummary`,
  status page cache, MCP) and give `partial` a sensible rendering; status badges keep
  their uptime numbers.
- **No uptime number changes anywhere**: uptime bars, badges, SLOs, reports and the
  availability API keep reading probe results. Add a test asserting the uptime of a
  resource with a declared `major_outage` and a green check is unchanged.
- Invalidate the status page cache / page memo (`PageMemoInvalidator`) on every impact
  write, as the publication writes already do.

### 5. status0 (public page)

Follow the mockups and `web/status0` conventions (i18n in every locale, `data-testid` on
every element).

- `active-incidents.tsx` and `incident-history.tsx`: under each incident, the affected
  components with their current impact (colored pill); each timeline update shows its
  `componentChanges` ("API: Major outage → Degraded performance").
- Component list: the declared impact replaces the live status while the publication is
  open; the legend gains the four levels, `partial_outage` in a new orange token between
  amber and red (add it to the theme tokens, light and dark).
- Overall banner handles `partial`.

### 6. dash0

- Publication page (`web/dash0/src/routes/orgs/$org/status-pages.$statusPageUid.incidents.$uid.tsx`):
  an "Affected components" card, one row per component with an impact `<select>`, the
  live check status beside it and who set it (person or automation), plus "Add component"
  (resources of the page only). Saving calls `PATCH` with `components`.
- "Post an update" form: an optional impact change per component, and a preview of the
  timeline entry the update will produce. Sends `components` on `AppendUpdateRequest`.
- Create-publication form: pick components and their impact.
- `incident-publications-panel.tsx` (incident page): show the components and impacts.
- Regenerate the API types the way the repo does; i18n keys in every dash0 locale.

### 7. Subscriber emails

`SubscriberUpdateEvent` gets the update's `componentChanges` (and the current
`components` for the first mail). The email templates list the changes in the reader's
language. Unchanged behaviour when there are none.

### 8. Docs

Update `web/docs/docs/features/status-pages.md` (and `incidents.md` if it covers
publications): the four levels, how a declared impact overrides the live status while the
incident is open, that uptime is never affected, how automation sets impacts and never
overrides a person's, and the API/MCP fields. Regenerate the API reference pages.

### Tests

- Backend, SQLite **and** Postgres:
  - `SetPublicationImpacts`: open/close semantics, same-level no-op, `operational`
    closes, the partial unique index rejects a second open row, transitions returned.
  - Create a hand-written publication on two components with different impacts; append an
    update changing one; the public projection shows both components and the update's
    `componentChanges`.
  - Resource of another page → rejected.
  - Auto-publish on a group resource: one member down → `partial_outage`, all down →
    `major_outage`, one recovers → back to `partial_outage`, all recover → impact closes
    and the publication resolves per `autoResolve`.
  - A person's impact on a component survives the automation's escalation and recovery.
  - Resolving closes every open impact and records the transitions.
  - Component list and roll-up use the declared impact while the publication is open, the
    live status once it is resolved; `partial` roll-up.
  - Uptime/availability numbers unchanged by a declared impact.
  - Webhook and subscriber event payloads carry the components and changes.
- Playwright: a dash0 spec (create a publication on two components, change one in an
  update) and a status0 spec (the public incident lists the components and the timeline
  shows both changes; the component list shows the declared impact). Extend
  `web/status0/e2e/incident-publications.spec.ts` rather than duplicating its setup.

## Done when

- An operator can publish a hand-written incident on two components with different
  impacts, change one of them in an update, and the public timeline shows both changes.
- An auto-published outage on a group resource moves between `partial_outage` and
  `major_outage` as members fail and recover, without touching an impact a person set.
- No uptime number changes on any page.
- Backend tests on SQLite and Postgres, the Playwright specs above, docs updated.

## Closing the issue

This spec closes #1119. The implementing PR body **must** carry a `Closes #1119` line so
the squash-merge closes it. When the spec is archived to `specs/done/`, verify the issue is
closed and, if the merge did not close it, close it by hand:

    gh issue close 1119 --comment "Implemented by <PR or commit>; spec: <archived spec path>"
