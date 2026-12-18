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
