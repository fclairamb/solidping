---
model: opus     # SQLite rebuild of a table other tables reference, a second reconciler, every group-aware read path
effort: high
pr: status-page-aggregates
automerge: false
---

# An aggregated status page component can only be built from a check group

## Problem

Issue #1273: a status page section can show a check, or a check group rolled up
into one component (spec 2026-08-01-03). A group is the only way to aggregate,
and a check belongs to one group at most. So groups have to serve two jobs at
once: how the team organizes its checks, and how the public page presents them.
A shared dependency (a database, a core API) cannot feed two public components.

The requester asks to aggregate checks selected by labels, or picked by hand,
in the same component shape a group gets today.

This also keeps the direction of discussion #1257 intact: a check stays in a
single group (the ownership tree that nested groups and team rights will hang
on), and the cross-cutting presentation moves to the status page.

## Decisions

- A resource gets a third target kind, an **aggregate**, next to `checkUid` and
  `checkGroupUid`. Exactly one of the three is set.
- An aggregate is defined by a **selector** with exactly one of:
  - `labels`: every check carrying ALL of these exact `key=value` labels;
  - `checkUids`: the checks listed, picked by hand.
- Membership is computed **at write time**, never while rendering: the
  selector is the source of truth, and a members table derived from it by the
  reconciler is what every reader uses. Same reasoning as the section selector
  (spec 2026-08-29-11, `server/internal/handlers/statuspages/selector.go`).
- An aggregate renders exactly like a group component: one name, one rolled-up
  status, one availability bar, no response time chart, members never listed
  publicly.
- A check can be a member of any number of aggregates, on any number of pages,
  and can also be shown alone on the same page.
- Incident auto-publish and component impacts for aggregates are the second
  spec of this PR (2026-12-06-03). Both ship in the same release.

## Proposal

### 1. Model (`server/internal/db/models/status_page.go`)

- New `ResourceSelector`:
  ```go
  type ResourceSelector struct {
      Labels    map[string]string `json:"labels,omitempty"`
      CheckUIDs []string          `json:"checkUids,omitempty"`
  }
  ```
  `Validate()`: exactly one of the two, else `ErrResourceSelectorEmpty` /
  `ErrResourceSelectorAmbiguous`. `labels` follows the section selector's
  rules exactly: extract the label checks of `SectionSelector.Validate`
  (non-empty, `SectionSelectorMaxLabels`, `LabelKeyPattern`, value length) into
  one helper both call, so the two cannot drift. `checkUids`: 1 to
  `ResourceSelectorMaxChecks` (200) entries, no duplicates.
  `Filter()` for `labels` returns the same `ListChecksFilter` shape as
  `SectionSelector.Filter` (Internal left nil, so internal checks never match).
  `Equal()` like `SectionSelector.Equal` (order-insensitive for `checkUids`).
- `StatusPageResource` gains
  `Selector *ResourceSelector \`bun:"selector,type:jsonb"\``. `IsGroup()` stays;
  add `IsAggregate()`.
- `StatusPageResourceUpdate`: `SetTarget` now writes all three target columns,
  exactly one non-nil (`CheckUID`, `CheckGroupUID` or `Selector`). Switching
  away from an aggregate deletes its member rows in the same transaction.
- `NewStatusPageAggregateResource(sectionUID string, selector *ResourceSelector, position int)`.

### 2. Migration (next free number: `051`, both engines, with downs)

Postgres (`051_v0_66_0.tx.up.sql`, or whatever the upcoming release is):

```sql
alter table status_page_resources add column selector jsonb;
alter table status_page_resources drop constraint status_page_resources_target_check;
alter table status_page_resources add constraint status_page_resources_target_check
  check (num_nonnulls(check_uid, check_group_uid, selector) = 1);

create table status_page_resource_members (
  resource_uid uuid not null references status_page_resources(uid) on delete cascade,
  check_uid    uuid not null references checks(uid) on delete cascade,
  created_at   timestamptz not null default current_timestamp,
  primary key (resource_uid, check_uid)
);
create index status_page_resource_members_check_idx on status_page_resource_members (check_uid);
```

Comments on the new column and table, as `008_v0_7_0` did. This is rolling
deploy compatible: the previous release only writes rows with a check or a
group, which satisfy the new constraint, and it reads an aggregate row as a row
with neither target (`resourceRollupInput` already skips it). Run
`TestPostgresMigrationsAreRollingDeployCompatible`.

SQLite cannot alter a check constraint: rebuild `status_page_resources`
(`create … _new`, copy every current column, `drop`, `rename to`, recreate the
four indexes). Traps:

- `status_page_resources` is referenced with `on delete cascade` by the
  publication impacts table of `049_v0_63_0` (`status_page_resource_uid`).
  Dropping it with foreign keys on would delete every declared impact. Turn
  foreign keys off around the rebuild with `--bun:split` PRAGMA statements,
  exactly as `009_v0_8_0.up.sql` does, so the file is a plain `.up.sql`, not
  `.tx` (a PRAGMA inside a transaction is a no-op,
  `wiki/conventions/migrations.md`). Say why in the file header.
- Copy the columns added after `008`: `auto_publish` (014), `managed_by_selector`
  (017), and anything later (read the current table, do not trust this list).
- SQLite's constraint: `check ((check_uid is not null) + (check_group_uid is not null) + (selector is not null) = 1)`.

### 3. Membership reconciler (`server/internal/handlers/statuspages/selector.go`)

- `reconcilePage` also reconciles every live aggregate resource of the page:
  desired members are the selector's matches, existing members are the rows of
  `status_page_resource_members`; insert the missing ones, delete the extra
  ones, one transaction per resource.
  - `labels`: `ListChecks` with `selector.Filter()`. Disabled checks stay
    members (the roll-up ignores them, as a group's does).
  - `checkUids`: the listed checks that exist and are not deleted. The stored
    list is left alone (it is the operator's intent); a deleted check simply
    stops being a member.
  - Above 200 matches, keep the first 200 in the stable order `desiredChecks`
    already uses (`checkSortName`), and report the overflow (below).
- `ListSelectorSectionPageUIDs` (both engines) also returns pages that hold a
  live aggregate resource, and `needsReconcile` considers aggregates. Every
  existing trigger then covers aggregates with no new call site: check create,
  update and delete (`checks.Service.reconcileStatusPageSelectors`), check
  group writes, status page writes (`reconcilePageBestEffort`) and the
  view-time backstop (`maybeReconcileOnView`).
- Creating or updating an aggregate reconciles its page synchronously (best
  effort, like a section selector edit), so the response already carries the
  member count.
- A reconcile that changed members evicts the page memo. Add a write path to
  the invalidation table (`memo_invalidation.go`, e.g.
  `WritePathAggregateMembers = "statuspages.reconcileAggregate"`) with its row
  in `pageMemoWritePathSites`, and cover it in the end-to-end memo table test.
- Aggregate members never claim a check for a selector section: "manual wins"
  (`manualCheckUIDs`) keeps looking only at check rows, as it does for groups.

### 4. Read paths (`server/internal/handlers/statuspages/`)

Every place that branches on `CheckGroupUID` gets an aggregate branch. Load the
member lists of all aggregates of a page in one query
(`ListStatusPageResourceMembers(ctx, resourceUIDs) map[string][]string`), and
the status counts in one query
(`GetStatusPageResourceMemberStatusCounts(ctx, orgUID, resourceUIDs) map[string]map[models.CheckStatus]int`,
enabled and non-deleted members only, the same filters as
`GetCheckGroupStatusCounts`). Both engines, dialect parity test.

- `expandResourceMembers` (`service.go` ~3427): an aggregate's members come
  from the members table, so availability merges them exactly like a group's.
- `enrichResourceInfo` / `resourceRollupInput` (~4864, ~4932): status through
  `models.RollupGroupStatus` and `publicCheckStatus`, name = the public name,
  in maintenance when any window from `ListMaintenanceWindowsForCheck` is
  active for any enabled member (the group rule, applied per member). Rename
  `pageHasGroupResource` to cover both, so the count queries are skipped on a
  check-only page.
- `resourceRecentResults` (~3627): no series for an aggregate. Today the guard
  is `CheckGroupUID != nil || len(memberUIDs) != 1`, so a one-member aggregate
  would leak its member's response times. Test that case explicitly.
- `affectedResourceNames` (`upcoming_maintenance.go`): a published window that
  targets a member (or a member's group) names the aggregate component.
- Badge, summary, embed and kiosk go through the same enrichment; check each
  `CheckGroupUID` branch in the package (`grep -n CheckGroupUID`) and in
  `incidentpublications/impacts.go` (`pageResources`, `resourceDisplayName`:
  an aggregate is named by its public name).

### 5. API (`service.go`, `handler.go`, `openapi.yaml`)

- `CreateResourceRequest` gains `Selector *ResourceSelectorRequest \`json:"selector,omitempty"\``.
  Exactly one of `checkUid`, `checkGroupUid`, `selector`, else
  `400 VALIDATION_ERROR` (`ErrResourceTargetInvalid`). `checkUids` entries
  accept a UID or a slug and are stored as UIDs; one that is not a check of the
  organization is a `400`. Strict decoding (unknown keys are a `400`), as
  `parseSelector` does.
- An aggregate needs a non-empty `publicName`: `400` on create without one, and
  on an update that clears it. There is no group name to fall back on.
- `UpdateResourceRequest` gains a raw `selector`: an object switches the
  resource to an aggregate or replaces its rule; setting `checkUid` or
  `checkGroupUid` switches it away and drops the selector and the members.
  More than one target in one request is a `400`.
- Admin payload (`StatusPageResourceResponse`): `selector`, `memberCount`,
  `selectorMatchTotal` and `selectorTruncated`, the names the section selector
  already uses (`web/dash0/src/api/hooks.ts` ~3860).
- Public payload: an aggregate carries neither `checkUid`, `checkGroupUid`,
  `selector` nor anything about its members. Extend
  `details_never_public_test.go` with an aggregate on every public endpoint
  (page, summary, badge, embed, kiosk). The selector spells out the
  organization's label taxonomy and must stay authenticated only.
- OpenAPI: the `StatusPageResource` schema and the resource create and update
  requests. The SDKs (Python, PHP, TypeScript) and the Terraform provider pick
  it up from the spec in their own repositories.
- MCP (`server/internal/mcp/tools_statuspages.go`): `selector` on the create and
  update resource tools and in the resource properties (~line 900), with the
  "exactly one of" wording updated.
- Manifest apply and status page export leave aggregate rows alone, as they do
  group rows today (`manifestapply/pages.go` skips any row without a
  `check_uid`; keep a test proving an aggregate survives a manifest apply).

### 6. dash0 (`web/dash0/src/routes/orgs/$org/status-pages.$statusPageUid.index.tsx`)

- `ResourceTargetKind` becomes `"check" | "aggregate"`. The aggregate tab has a
  source `SegmentedControl`: **Check group** (today's picker), **Labels**
  (`LabelInput`, as in `components/shared/section-membership.tsx`) and
  **Checks** (the multi-check picker the check tab already has; here it builds
  ONE component instead of one per check).
- Public name is required in the Labels and Checks sources, with the reason
  shown under the field.
- After saving, the row shows the member count
  (`data-testid="resource-member-count"`). A selector matching nothing shows a
  warning; a truncated one shows "first 200 of N" (reuse the alert style of
  `selector-claimed-elsewhere-alert.tsx`).
- `EditResourceTargetDialog` can switch between all sources. In the Checks
  source, a listed check that was deleted is shown as deleted and dropped on
  save.
- i18n in every dash0 locale (`web/dash0/src/locales/*/statusPages.json`).
- status0 needs no new UI, but `web/status0/src/api/hooks.ts` documents that a
  resource may have neither `checkUid` nor `checkGroupUid` (an aggregate).

### 7. Docs

`web/docs/docs/features/status-pages.md`: the three ways to build an aggregated
component, that a check can feed several components while staying in one
group, and that membership follows labels on its own.

## Acceptance criteria

- [ ] A `labels` aggregate contains every non-internal check carrying all its
      labels; adding the label to a check makes it a member, removing it drops
      it, with no action on the status page.
- [ ] A `checkUids` aggregate contains exactly the listed checks; deleting one
      of them removes it from the members, and the dashboard shows it as deleted.
- [ ] The same check can be a member of two aggregates of the same page.
- [ ] An aggregate's status, availability and maintenance follow the group
      rules (all enabled members down: down; some: degraded; disabled members
      ignored; a member in maintenance puts the component in maintenance).
- [ ] No public endpoint exposes an aggregate's selector, members or count, and
      an aggregate with a single member has no response time series.
- [ ] Rendering a page never evaluates a selector: the members table is the
      only membership the read path uses.
- [ ] On SQLite, the migration preserves every existing resource and every
      declared impact that references one.

## Tests

- `models`: `ResourceSelector.Validate` table (empty, both set, label rules,
  0 and 201 check UIDs, duplicates), `Equal`.
- Migration round trip on both engines: existing check and group rows survive,
  a row with zero or two targets is rejected, the down migration restores the
  old constraint. SQLite: seed a resource with a declared impact (049 table),
  run 051, assert both rows are unchanged and `PRAGMA foreign_keys` is back on
  (mirror `migration_009_slug_rebuild_test.go`).
- Dialect parity: the members and member status count queries return the same
  result on SQLite and Postgres.
- Reconciler (next to `selector_test.go`): label added or removed on a check
  update, check deleted, internal check never matched, 201 matches truncated
  to 200 with `selectorTruncated`, the backstop repairs a deleted member row,
  a membership change evicts the memo and a no-op reconcile does not.
- Service (next to `group_resource_test.go`): the create and update validation
  matrix; roll-up, availability merge, maintenance and the one-member
  response-time case; upcoming maintenance names the aggregate.
- Manifest apply leaves an aggregate untouched.
- dash0 Playwright: create a Labels aggregate and a Checks aggregate, see the
  member count, switch one to a check group and back.
- status0 Playwright: an aggregate renders one row, with no response time chart.

## To verify

- Whether a hand-picked `checkUids` list may include internal checks. A single
  check resource can target any check of the organization today; the
  recommendation is the same rule for a hand-picked list, and never for labels.
- Whether status0 keys or links anything on `checkUid` / `checkGroupUid` that
  would break on a resource with neither (`web/status0/src/components/`).
- Every check write path reaches `reconcileStatusPageSelectors` (bulk edits,
  manifest apply of checks, MCP check tools); the backstop covers a miss within
  a minute, but a missing trigger should be a bug, not the norm.
