---
sidebar_position: 41
title: Sample checks
---

# Sample checks

Since v0.70.0.

A fresh install is not empty: on its first boot SolidPing creates a few sample
checks in the default organization, so the dashboard, the charts and the
incident pages have something to show before you add your own checks.

## What a fresh install creates

Between 10 and 15 checks, all against public sites:

- `google.com`, `github.com` and `solidping.io`: a ping, the website and port
  443;
- the DNS record of `cloudflare.com` (never a public DNS resolver).

A sample this server cannot run at all (the ping, when the server cannot open
an ICMP socket) is not created, and the log says how to fix it.

To start with an empty organization, set `SP_SAMPLE_CHECKS=false` before the
first boot (see the [configuration](../configuration/index.md)). It is read on
the first boot only: changing it later neither removes nor adds checks.

## The Sample label

Every sample carries a **Sample** badge in the checks list, in the split-view
preview and on its own page, at every screen width (on a phone it sits on the
line under the name). The tooltip says why it is there.

Above the checks list, a notice says how many checks are samples, with a
**Show the samples** link that narrows the list to them
(`/checks?sample=true`). The dashboard shows the same count on one line under
its counters, with a link to that list.

![The checks list of a fresh install: the notice above it says 3 of the checks are samples and 1 could not run from this server, with the buttons Remove the samples and Keep them; each sample row carries the Sample badge, and the paused one reads Could not run here](/img/sample-checks/checks-list.webp)

## A sample that never worked here

A server behind a firewall, or without outbound access to one of the hosts,
cannot run every sample. A sample that fails is not an outage of the site it
watches, so it gets a grace period instead of an incident:

1. Until its first success, a failing sample opens no incident. Its page says
   it has not succeeded from this server yet.
2. If it still fails **10 minutes** after its first failure, the server pauses
   it (disables it), keeps the error, and records a
   `check.sample_unavailable` event ("Sample paused: could not run here").
3. One success makes it an ordinary sample: from then on it opens incidents
   like any other check.

A paused sample reads **Could not run here** in the checks list, in neutral
tones (never red), and its page shows the last error. For a ping sample, the
page links to [why ICMP may not work here](./check-types.md#icmp).

### Try again

Fix the cause (open the firewall, grant the ICMP capability), then click
**Try again**, on the check page or in the row menu of the checks list. The
sample is enabled with a new 10-minute grace period.

## Remove the samples, or keep them

The notice above the checks list has two buttons, shown to the members who may
delete checks (not to viewers):

- **Remove the samples** opens the bulk delete with every sample. It lists what
  will be deleted and what is skipped, and needs one click to confirm, without
  typing the count. A sample is easy to recreate: the **Load sample…**
  picker of the check form offers samples for each check type.
- **Keep them** turns every sample into a regular check, at once: the badges
  and the notice go away, and nothing else changes. A paused sample stays
  disabled; enable it yourself when it can run.

Editing a sample and changing its target makes it yours too: it stops being a
sample. A rename, or disabling it, does not.

## API

- Checks carry `"sample": true` and a `sampleState` (`pending`, `ok` or
  `unavailable`); ordinary checks carry neither.
- `GET /api/v1/orgs/{org}/checks?sample=true` lists the samples,
  `?sample=false` everything else.
- `GET /api/v1/orgs/{org}/checks/stats` counts them in `samples`.
- `PATCH /api/v1/orgs/{org}/checks/{uid}` with `"sample": false`, or the bulk
  `PATCH /api/v1/orgs/{org}/checks` with `"changes": {"sample": false}`, keeps
  them as regular checks. `"sample": true` is refused.
