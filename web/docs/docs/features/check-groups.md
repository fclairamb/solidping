---
sidebar_position: 10
title: Check Groups
---

# Check Groups

Check groups let you organize related checks — everything behind one service, one
customer, or one environment — into a named collection. Groups keep large check lists
navigable and drive two behaviors that matter during an outage: **grouped pagination**
and **grouped incident display**.

## What a group is

A check group has a name, a URL-friendly slug, an optional description, and a sort
order. Each check optionally belongs to exactly one group via its `checkGroupUid`
(a check with no group is ungrouped). The group tracks how many checks it contains
directly (`checkCount`, sub-groups excluded).

## Sub-groups

A group can sit inside another group, up to **three levels** deep: for example
*Platform → Payments → Card API*. A group with no parent is a top-level group.

Anything that targets a group covers its whole subtree:

- the checks and incidents lists filtered by a group show the checks of its
  sub-groups too;
- a maintenance window, a status page section or component, an SLO, a report
  or a declared incident scoped to a group covers its sub-groups;
- the group's status and `memberStatusCounts` roll up every enabled check below
  it (`checkCount` stays the direct count);
- a sub-group without its own escalation policy inherits the nearest ancestor's
  (see [Group-level escalation policy](#group-level-escalation-policy)).

Pick the parent in the **Parent group** field of the group form, or set
`parentUid` (a group UID or slug) through the API. On update, an empty
`parentUid` moves the group back to the top level, and a group always moves with
its sub-groups. A move that would put a group under itself or one of its
sub-groups, or that would go past three levels, is refused with a
`VALIDATION_ERROR`. Deleting a group moves its sub-groups up to its parent,
with their checks; the deleted group's own direct checks are removed from the
group and become ungrouped (the delete confirmation says how many).

In the checks list, sub-groups are shown inside their parent's section;
collapsing a parent hides them, and the move up/down arrows reorder a group
among its siblings.

### Who can edit a group

Members with the user role or above edit every group. A [team](./teams.md) with
the edit right on a group lets its members, viewers included, edit that group,
its sub-groups and their checks. The group's edit page lists those teams.

### The slug is the stable identifier for scripting

`GET`/`PATCH`/`DELETE` requests accept either the group's UID or its slug in the
URL, and the slug is what shows up in incident payloads as `checkGroupSlug`. That
makes the slug — not the UID — the identifier to put in DevOps scripts, CI jobs,
and other tooling that addresses a group by name. The dashboard's group edit page
and "New Group" dialog both let you set it directly (auto-derived from the name if
you leave it blank on create); changing an existing group's slug breaks anything
still using the old one, since there is no redirect from an old slug to a new one.

## Group status

Every group also carries a derived, read-time `status` plus a
`memberStatusCounts` breakdown (wire status → count), computed from its
**enabled** member checks — no new stored state, and nothing that changes
alerting (see [Grouped incident display](#group-incident-correlation) below).
Disabled and deleted checks never affect the rollup.

| Enabled members | Group status |
|---|---|
| None, or all `created` | `created` |
| All `down` | `down` |
| Some (not all) `down` | `degraded` |
| No `down`, at least one `validating` | `validating` |
| No `down`/`validating`, at least one `warning` | `warning` |
| Otherwise, at least one `stale` (no data) | `stale` |
| Otherwise, at least one `up` | `up` |

The worst member wins: `down` > `validating` > `warning` > `stale` > `up`. A
group whose members have all stopped reporting reads `stale`, never `created`.

This mirrors a check's own status vocabulary, so the same status colors and
labels apply — a group reads as one thing, not four.

## Group-level escalation policy

A group can carry its own escalation policy that member checks inherit. Escalation
resolution walks a chain, most specific first:

1. The **check's own** escalation policy, if set.
2. Otherwise the **group's** escalation policy, if the check belongs to a group that has one.
   A sub-group without a policy uses its parent's, then its grandparent's.
3. Otherwise the **organization default** policy, if configured.
4. Otherwise no escalation.

This means you can set paging behavior once per service group instead of per check,
and still override it on an individual check when needed.

## Grouped pagination

When checks are grouped, the dashboard paginates by group rather than flattening
everything into one long list, so you see a service's checks together and can page
through many checks without losing that structure.

## By-host view

Groups are whatever you made them — often organized by check *type* ("TLS
certificate expiry" for 40 hosts) rather than by host, so the grouping that best
matches real-world failure correlation — everything probing the same host — may not
exist anywhere in your group structure. The checks list's **Group by: Groups / Host**
toggle switches to a by-host view without requiring you to reorganize anything: every
check is bucketed by its derived `targetHost` — the config's `host` field when
present, else the hostname parsed from `url`, else `target` — with checks that have
none of those fields (e.g. heartbeat/email passive checks) in a trailing "No host"
section.

`targetHost` is **derived at read time, not stored**: it is recomputed from each
check's config on every response, so renaming a host in one check's config moves that
check to a different section the next time you load the page — there is nothing to
migrate or keep in sync. It has no effect on alerting, groups, or status pages; it is
purely a dashboard view. The checks list API also accepts `?sort=targetHost` if you
want to page through checks in host order yourself.

## Grouped incident display {#group-incident-correlation}

Incidents are always per-check: a member of a group that fails opens its own
incident and pages its own channels. The grouping shows up where it helps rather
than in the data — the dashboard lists a group's active incidents under a
*"RabbitMQ — 2/6 down"* header, and a group published as one status-page
component produces one public incident however many members are down. See
[Incident Management](/features/incidents#group-incidents-correlated-outages)
for the details, including what changed in v0.18.0.

## Managing groups

Create, list, update, and delete groups from the dashboard or the REST API:

```bash
# List groups
curl -H "Authorization: Bearer $TOKEN" \
  http://localhost:4000/api/v1/orgs/default/check-groups

# Create a group
curl -X POST http://localhost:4000/api/v1/orgs/default/check-groups \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"name":"Payments API","slug":"payments-api","description":"Everything behind checkout"}'

# Create a sub-group under it (parentUid takes a UID or a slug)
curl -X POST http://localhost:4000/api/v1/orgs/default/check-groups \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"name":"Card API","parentUid":"payments-api"}'
```

## Assigning a check to a group

There are four ways, and they all write the same field:

- **The check form.** Open a check (or create one) and pick a group in the
  **Group** field. The field is always there — if you have no groups yet, it says
  so and offers to create one on the spot.
- **A prefilled new-check link.** `/orgs/<org>/checks/new?group=<slug>` opens the
  form with that group already selected — handy from a runbook or a wiki page.
- **The Change group row action** on the checks list, for a check that already
  exists.
- **The API**, by setting `checkGroupUid` on create or update. Config-as-code
  documents carry the same field.

## Groups vs labels

A check belongs to **one group** and carries **any number of
[labels](./labels.md)**. Use a group for "what this check is part of" — it
drives escalation, incident correlation and status-page rollups. Use labels for
"how I want to slice the list" — they filter, and they can select checks onto a
status page.

| | Check groups | [Labels](./labels.md) |
|---|---|---|
| How many per check | 0 or 1 — exclusive | any number |
| Shape | a named entity: name, slug, description, sort order | free `key=value` pairs |
| Organizes the checks list | yes — the list is paginated and rendered group by group | no — filter only |
| Escalation policy | a group can carry one that its members inherit | never |
| Incident correlation | yes — a group's incidents are shown together | no |
| Status pages | publish a whole group as one component, or select its checks into a section **By group** | select checks into a section by label |
| SLOs, maintenance windows | can be scoped to a group | no |

They are not alternatives. A check typically lives in one group *and* carries
several labels — see [Labels](./labels.md) for the tagging side.
