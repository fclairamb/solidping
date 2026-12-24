---
sidebar_position: 40
title: Dashboard
---

# Dashboard

The dashboard is the first page of an organization: the overall status, the
availability figures, the active incidents, the list of every check. The
recent activity is on the Events page, in the sidebar.

## First steps

On a fresh install the dashboard already shows a few
[sample checks](./sample-checks.md) against public sites, with one line under
the counters saying how many there are and how many could not run from your
server. Follow its link to the checks list to remove them or keep them in one
click, then add your own checks.

## Availability window

The selector in the page header switches the availability figures between the
last 24 hours, 7 days and 30 days. The choice is saved on your account.

Probes recorded during a planned [maintenance window](./maintenance-windows.md#dashboard-availability) are left out of the figures and of the glance strips by default (a setting in the organization settings).

## Current issues

*Since v0.78.*

The card shows when something is wrong right now, and lists in one place:

- the active incidents, the five most recent ones, each with its state on the
  [status pages](./status-pages.md) it is published on;
- the entries still open on a status page with no active incident: the
  incident is resolved but its entry was left open, or the entry was declared
  on the page directly. **Resolve on the status page** closes one with a
  standard "resolved" message. It asks for a confirmation when the entry was
  declared on the page.

## Filters

*Since v0.71.*

The bar under the page header is the filter bar of the checks page: a search
on the check name and slug, then the status, type, group and label filters.
It scopes everything below it, like the availability window: the **Checks**
and [Recent failures](#recent-failures) cards list only the matching checks, and the banner and the counters (the
number of checks, the checks down, the availability) are computed on them by
the server, so the number of checks always equals the number of rows. A
**Filtered** badge next to the organization name says the page shows part of
it.

The **Current issues** card and the active incidents counter do not follow the
filter yet: they stay on every check of the organization and say "all checks"
while a filter is active.

The filter lives in the page address (`?group=production&status=down`, the
same parameters as the checks page), so a filtered dashboard can be shared or
bookmarked and survives a reload. It is not saved on your account: the
**Dashboard** link of the sidebar always opens the whole organization. The
links of the counters and of the banner open the checks page with the same
filter, the **Down** counter adding `status=down`.

**Reset** clears the status, type, group and label filters. A filter that
matches no check says so, with a button that clears it.

The counters come from
`GET /api/v1/orgs/{org}/checks/stats`, which takes the
same `q`, `status`, `type`, `checkGroupUid` and `labels` parameters as the
checks list.

## Recent failures

*Since v0.78.*

The **Recent failures** card lists the checks that failed in the last 24 hours,
one row per check, whether or not an incident opened. It is where a short
failure that recovered before the
[confirmation period](./incidents.md) ran out still shows, with its reason.

A failed run is a result in **down**, **timeout** or **error**. Warnings,
degraded and abandoned runs are not failures.

Each row shows the time of the latest failure, the check, its type, the reason,
the number of failed runs, the incident (`#42`) if one was open in the window,
and the current status: **Up** means the check recovered. Expand a row to see
its last 5 failed runs, and click one to open its result.

The checks without an active incident come first, then those with one, each
part by latest failure, so a large outage does not hide the short failures. The
card shows 10 checks and says when there are more.

The window is always 24 hours, whatever the availability selector says. If your
server keeps raw results for a shorter time (see
[data retention](../configuration/data-retention.md)), the window is that time.

Runs recorded during a [maintenance window](./maintenance-windows.md#dashboard-availability)
are left out when the organization excludes maintenance from availability (the
default), so the count can be lower than the number of failed runs on the check
page.

The card follows the [filters](#filters). It is read from
`GET /api/v1/orgs/{org}/checks/recent-failures`.

## Checks

The **Checks** card lists every check of the organization, with the number of
checks next to its title. The order is computed by the server over the whole
organization, so a failing check is always at the top, however many checks you
have:

1. the enabled checks that need attention (any status but up and created),
   the most recent status change first;
2. the other enabled checks, by name (case does not matter);
3. the disabled checks, by name, whatever their last status.

Each row shows the check's strip over the selected
[availability window](#availability-window): click a cell to open the check's
chart on that period. The list loads 50 checks at a time as you scroll, and its
last line says when every check is shown. The **Manage checks** link opens the
checks page, where you edit, group and import checks.

The list follows the statuses while you read it: a check that changes status
moves to its new place at the next refresh (every few seconds).

The former 10 / 25 / 50 / 100 rows selector is gone, and with it the use of the
`glanceRows` user preference: the API still accepts and returns it, but the
dashboard ignores it.
