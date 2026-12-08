# Nested check groups

Discussion #1257 (issue #1250). First step of the teams work: teams
(`2026-12-08-03`) grant rights on check groups, and a team needs to create its
own groups without asking anyone. Sub-groups are how it does that.

## Problem
A check group is flat. An organization with several projects, each with
sub-projects or components, has one level to sort them, and labels for the
rest. The commenters of #1257 asked for groups containing groups, and for a
way to switch to one project and see only its checks.

## Decisions (Florent, discussion #1257, 2026-12-06/08)
- A check group can have a parent group, in the same organization: `parentUid`.
  At most **3 levels** (`models.MaxCheckGroupDepth`): project, sub-project,
  component. A top-level group has depth 1.
- A check still belongs to at most one group. Slugs stay unique in the
  organization (not per parent), so an API or Terraform reference survives a
  move.
- **What targets a group targets its sub-groups too.** Everywhere a check group
  selects checks, it selects the checks of the group and of its descendants:
  - the checks list filter `checkGroupUid` (and the incidents list filter);
  - status page sections with a `checkGroupUid` selector, and status page
    components showing a group (status, availability, maintenance);
  - maintenance windows, SLOs, report schedules and declared incidents that
    target a group;
  - the status rollup of a group (`status`, `memberStatusCounts`);
  - the status page resources a check's incident is published to (a component
    showing a parent group covers the checks of its sub-groups).
- **Escalation policy**: a check without its own policy takes the one of its
  group, then of the nearest group above it, then the organization default.
- `checkCount` stays the number of checks directly in the group, so the
  delete confirmation still says how many checks lose their group.
- **Moving a group** (`PATCH` with `parentUid`) is refused with a validation
  error when the parent does not exist, is the group itself or one of its
  descendants, or when the moved group and its sub-groups would go deeper than
  3 levels. `parentUid: ""` moves it to the top level.
- **Deleting a group** moves its sub-groups to its parent (or to the top level).
  Its checks lose their group, as today. Nothing else is deleted.

## Implementation
- Migration: `check_groups.parent_uid` (nullable, references `check_groups`,
  `on delete set null`) and an index on `(organization_uid, parent_uid)`,
  both dialects.
- `db.CheckGroupSubtreeSQL(root)`: the one SQL fragment that answers "the live
  group `root` and its descendants". With 3 levels it is a single self-join,
  dialect-neutral, and `root` can be a bound `?` or a column (the reverse
  question, "is this target an ancestor of the check's group", uses the
  target's column as root).
- `models` tree helpers (depth, ancestors, subtree height) for the service
  validation and the escalation walk.
- API, OpenAPI, MCP (`create_check_group` / `update_check_group` take
  `parentUid`), dash0 (parent picker on the group form, nested sections in the
  checks list, the group filter includes sub-groups), docs
  (`features/check-groups.md`).

## Out of scope
- Teams and rights (`2026-12-08-03`).
- A check in several groups: refused in #1257, labels and aggregated status
  page components (#1273) cover it.
- Terraform `solidping_check_group.parent_uid` and the SDKs: they pick up the
  new field from the OpenAPI spec once this is released.

## Acceptance criteria
- [ ] A group can be created under a parent and moved, with the depth, cycle
      and organization checks above, on both database engines.
- [ ] Deleting a group moves its sub-groups up.
- [ ] Every consumer listed in Decisions covers the sub-groups' checks, with a
      test on both engines for the shared SQL fragment.
- [ ] A check in a sub-group inherits the nearest escalation policy above it.
- [ ] The dashboard shows and edits the hierarchy.
