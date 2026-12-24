---
sidebar_position: 12
title: Region Placement
---

# Region placement

Every check runs from one or more regions. A check is placed in one of two
ways:

| | Pinned | Automatic |
|---|---|---|
| Who chooses the regions | You, explicitly | SolidPing |
| When a region goes offline | The check stops getting results and shows **No data** | The check is moved to a healthy region within a minute |
| Private locations | Yes | Never |

## Automatic placement (the default)

A new check with no region list is placed **automatically** on **2 regions**
(`regionCount`). SolidPing considers the regions in this order:

1. your organization's default regions;
2. the platform's default regions;
3. every other region;

and keeps only the ones that:

- are in the check's `regionPool`, when you set one (empty means any cloud region);
- can run the check: a `browser` check needs a region with headless Chrome, an
  `ipVersion: ipv6` target a region with IPv6 egress;
- are healthy right now (a live worker, no ongoing outage).

It then takes the first N. The same inputs always give the same placement.

`regionCount` is reduced, with a warning in the response and in the form, when
fewer regions can run the check, or when your plan's checks-per-minute limit
only fits fewer runs per period (each region runs the check once per period).

### When a region goes offline

SolidPing evaluates every region once a minute. When a region has checks
assigned and no live worker (about 5 minutes after its last worker was seen),
every automatically placed check running there is moved:

- to the next healthy region in its own order that it does not already use;
- its new run is due immediately;
- a **Check Moved to Another Region** event (`check.placement_changed`) records
  `from`, `to` and the reason, and shows on the check page as its placement
  history.

A check with no healthy region left keeps its placement and shows **No data**,
exactly like a pinned one, and is retried every minute while the region stays
offline. **A check never moves back** on its own when the region recovers:
placements stay stable, which keeps the timing of every check stable too.

## Pinned placement

Choosing regions yourself (**Choose regions** in the check form, or an explicit
`regions` list in the API) pins the check: it runs from exactly those regions
and is never moved. If a pinned region goes offline, the check shows **No data**
and your organization's admins are told by email.

Private locations (`@my-location`) are always pinned: their credentials are
sealed to that location's agents and the target may only be reachable from
inside it.

## Switching

- **One check:** in the check form, **Choose regions** pins it and **Use
  automatic placement** makes it automatic. Over the API, `PATCH` with
  `"placement": "auto"` (it keeps its current regions and region count) or
  `"placement": "pinned"` (it keeps its current regions), or an explicit
  `regions` list to pin it somewhere else. `"regions": []` puts a check back on
  the default placement.
- **Every pinned check at once:** **Automatic placement** on the checks list.
  Each check keeps its region count, and its regions while they are healthy, so
  its cost does not change; it gains failover. Checks on a private location
  stay pinned.
- **Pin many checks to the same regions:** **Set regions…** in the ⋯ menu of
  the checks list opens a dialog with a region picker. It applies to the checks
  currently matched by the list's filters (type, status, group, search) and
  shows how many that is before you confirm.
- **Over the API, many checks at once:** `PATCH /api/v1/orgs/{org}/checks` with
  `{"checkUids": [...], "changes": {...}, "dryRun": false}` applies `changes`,
  shaped like a single-check `PATCH` body, to every listed check (at most
  1000). For example `{"placement": "auto"}`, `{"regions": ["eu-fr-paris"]}`,
  `{"enabled": false}` or `{"period": "00:05:00"}`. A bulk update accepts
  `enabled`, `resolveOpenIncidents`, `period`, `checkGroupUid` (a group of the
  org, or `""` to ungroup), `placement`, `regions`,
  `regionCount`, `regionPool`, `confirmationPeriodSeconds` and
  `recoveryPeriodSeconds`; any other field is refused. The answer lists the
  updated checks in `data` and the `skipped` ones with their reason
  (`not_found`, `read_only`, `rejected` with the validation message, `error`),
  plus the `warnings` a single update would return. `"dryRun": true` runs every
  validation without writing.
- `POST /api/v1/orgs/{org}/checks/auto-placement` is deprecated and will be
  removed after 2026-12-15: use the bulk `PATCH` with `{"placement": "auto"}`.

Checks created before automatic placement existed are pinned, with one
exception: a check whose regions were exactly the platform's default regions
(nobody chose them) was switched to automatic placement with the same regions
and the same region count.

## Confirming across regions (`failQuorum`)

When a check runs from several regions, `failQuorum` says how many of them must
be failing, for the whole confirmation period, before the check is **down**
and an incident opens.

| `failQuorum` | Meaning |
|---|---|
| `default` | all regions for 1 or 2 regions, a majority for 3 or more |
| `all` | every region. Any passing region restarts the confirmation |
| `majority` | more than half: 2 of 3, 3 of 4, 3 of 5 |
| a number | that many regions (capped at the check's region count) |

With 3 regions and the default (2 of 3):

- one region failing: the check shows **Regional issue** (a `warning`) with
  the failing region. No incident, no notification.
- two regions failing for the confirmation period: the check is **down** and
  an incident opens.
- recovery works the same way: the incident resolves once fewer than 2 regions
  have been failing for the recovery period. A region still failing then shows
  as a regional issue.

Only the check's current regions count. When a check is moved to another
region, what the old region last reported is ignored, and the new region counts
once it reports. A region silent for longer than the "No data" threshold
(3 periods, at least 5 minutes) does not count either.

Since v0.78, a check that needs all its regions to fail (2 regions with the
default, or `all`) follows the same rule when its regions disagree:

- one region keeps failing while another passes: the check is **validating**
  for the confirmation period, then shows **Regional issue** until the regions
  agree again. No incident opens.
- an incident already open resolves once a region has passed for the recovery
  period, even if another region still fails.

With a confirmation period of 0, such a check opens its incident when the last
region confirms the failure, not on the first failing region. To open on one
failing region, set `failQuorum` to `1`. On the public status page a regional issue shows as a warning, like any other.

## API and config-as-code

| Field | Meaning |
|---|---|
| `placement` | `pinned` or `auto` |
| `regionCount` | automatic only: how many regions run the check |
| `regionPool` | automatic only: candidate cloud regions; empty means any |
| `regions` | where the check runs now: your list when pinned, the current placement when automatic |
| `failQuorum` | `default`, `all`, `majority` or a number (a JSON string or number) |
| `effectiveFailQuorum` | read-only: what `failQuorum` resolves to for the current regions |

An automatically placed check exports as `placement: auto` with its
`regionCount` and `regionPool`, and **no** `regions`: those belong to the
scheduler, and re-importing them would pin the check. In a document,
`placement: auto` with no `regions` is meaningful: it switches an existing
pinned check to automatic placement. `placement: auto` together with a
`regions` list is refused (`INVALID_PLACEMENT`).
