---
sidebar_position: 40
title: Dashboard
---

# Dashboard

The dashboard is the first page of an organization: the overall status, the
availability figures, the active incidents, a "Checks at a glance" card and the
recent activity.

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

## Checks at a glance

The card lists the checks that need attention first (most recent change first),
then the healthy ones by name, then the disabled ones. It shows 10 checks by
default. Use the **10 / 25 / 50 / 100** selector in the card header to show more
of them, for example when you monitor a few dozen containers and want them all
on the first page.

The choice is saved on your account (`glanceRows` in the user preferences, see
`PATCH /api/v1/auth/me`). In a demo or impersonation session it only applies to
the page you are looking at. The "View all" link at the bottom of the card
always opens the full list of checks, whatever the number of rows.
