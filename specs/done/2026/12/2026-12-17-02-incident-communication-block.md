---
model: sonnet
effort: high
---

# The incident page does not explain how the check, the incident and its status-page publication relate

GitHub Issue: https://github.com/fclairamb/solidping/issues/1512

## Source

A German Unraid video tutorial (Easy Tec, published 2026-11-02, so v0.43 or close) spends about
7 minutes handling one incident and calls it confusing. Read from auto-translated captions, so
the wording is approximate. What tripped the creator up:

- Acknowledging the incident changes nothing on the status page, and nothing says that is
  expected or what to do next.
- Updates can be posted from two places on the incident page ("Status updates" and the
  "Published on" panel); they land in different spots of the status page, and the same text
  shows twice.
- Resolving the publication does not resolve the incident, which stays in the incidents list.
- Resolving the incident does not clear "System Outage" while the check still fails, and the
  incident can reopen.
- They reload the status page by hand after each action (it polls, nothing says so).

The report is right on every point. Nothing in the model is wrong: the three states are separate
on purpose, and `web/docs/docs/features/status-pages.md` § "Page, publication, update"
(line 556) already explains it. What is missing is that the dashboard never says so, and one
real duplicate on the public page.

## Problem

- **Two unrelated "post an update" entry points.** `incidents.$incidentUid.tsx:1354-1356`
  renders `StatusUpdatesPanel` (line 497) then `IncidentPublicationsPanel`
  (`components/incidents/incident-publications-panel.tsx`). The first posts a *standalone*
  status update tagged `incidentUid` (dialog at line 301, `useCreateStatusUpdate`), with no
  `incidentPublicationUid`; the second publishes the incident and links to the publication page
  where thread updates are posted. Nothing tells the operator which one their customers will read
  under the active incident.
- **The same text twice on the public page.** Publication thread updates are ordinary
  `status_updates` rows with `incident_publication_uid` set
  (`incidentpublications/service.go:1484` `newPublicationStatusUpdate`). The public page's
  `recentUpdates` come from `ListPublicStatusUpdates`
  (`db/sqlite/status_update.go:114`, same in postgres), which selects every update of the page
  with no filter on `incident_publication_uid`. status0 then renders them in the "Recent updates"
  timeline (`web/status0/src/components/shared/status-page-view.tsx:902-910`) *and* inside the
  active incident's card: a thread update appears twice while the publication is open.
- **Resolution is per object, silently.** The incident's Resolve button (`handleResolve`,
  `incidents.$incidentUid.tsx:877`) and the publication's "resolved" state
  (`status-pages.$statusPageUid.incidents.$uid.tsx`) are independent, which the docs justify
  (status-pages.md:582-588), but neither UI offers to close the other or says that the component
  dot follows the check, not the incident, and that a relapse reopens the same incident
  (status-pages.md § Resolving, line 631).
- **Acknowledge says nothing about the public side.** `handleAcknowledge` (line 832) only toasts
  "acknowledged".
- **No link from the dashboard to the explanation**, and no hint of the public page's refresh
  cadence (`web/status0/src/lib/refresh-interval.ts`, `refreshIntervalSeconds`).

## Why a spec

- A product/UX decision the reporter did not settle (where updates are posted, whether to couple
  the two resolutions).
- Over ~4 source files: the incident page, the publication page, status0's timeline, docs, i18n
  in every dash0 locale, plus tests.

## Proposal

1. **"Communicate" block on the incident page** (`incidents.$incidentUid.tsx`), replacing the
   two stacked cards `StatusUpdatesPanel` + `IncidentPublicationsPanel`:
   - Three states side by side, each a badge with one line of explanation:
     **Check** (live status: up / down / degraded), **Incident** (active / acknowledged /
     snoozed / resolved), **Status page** per publication (not published / investigating /
     identified / monitoring / resolved, with the page name and a link to the public page).
   - A **next suggested action** line computed from the three states, e.g. "Not public yet:
     publish it on a status page", "Published as investigating: post an update for your
     customers", "Check is up again: resolve the publication", "Publication resolved but the
     incident is still active: resolve the incident".
   - One **Post an update** action: when the incident has publications, it posts into the
     publication's thread (page picker when there are several), through the existing
     publication-append endpoint. The standalone "Add update" button goes away from this page
     (see open question 1).
   - A "How checks, incidents and status pages relate" link to the docs anchor (step 5).
   - A note under the status-page badge: "The public page refreshes every N s" from the page's
     `refreshIntervalSeconds` (default when unset).
   - `data-testid` on the block, each state badge, the next-action line and every button.
2. **Acknowledge toast**: when the incident has an open publication, or a page would auto-publish
   it, the success toast adds "Acknowledging is internal: your status page is unchanged."
3. **Coupled resolution, offered, never automatic**:
   - Resolving the incident when it has an open publication opens a confirm dialog with a
     checkbox "Also resolve the publication on <page>" (default on) and the sentence "The status
     page keeps showing the component as down until the check passes; if the check fails again,
     this incident reopens." Unchecked keeps today's behaviour.
   - On the publication page, setting the state to `resolved` while the linked incident is still
     active shows a checkbox "Also resolve incident #N" (default off when the check is still
     failing, on when it is up), with the same sentence.
   - Both are two existing API calls made by the client, in sequence; a failure of the second is
     reported in its own toast, the first stays done.
4. **No duplicate on the public page**: status0's "Recent updates" timeline drops every update
   whose `uid` appears in `activeIncidents[].updates[].uid` (they are shown in that incident's
   card). Once the publication resolves, its updates show in the timeline as history, as today.
   Client side in `status-page-view.tsx`: the public `StatusUpdatePublicResponse`
   (`statuspages/service.go:565`) does not expose `incidentPublicationUid`, but
   `PublicIncidentUpdate.UID` (line 630) is the same row's UID, so no API change.
5. **Docs**: a short section "Checks, incidents, publications and updates" in
   `web/docs/docs/features/incidents.md` (anchor `#communicate`), with a table of the three
   states, who moves each one, and what customers see; link it to the existing status-pages.md
   § "Page, publication, update" and § "Resolving" instead of repeating them. Translate it in
   the docs locales as the repo does for other pages.
6. **Tests**:
   - status0 Vitest: a thread update of an active publication is not in the timeline, the same
     update of a resolved publication is.
   - dash0 Vitest for the next-action function (every combination of check / incident /
     publication state).
   - Playwright on the incident page: the Communicate block shows the three states; posting an
     update from it lands in the publication thread (and not as a standalone update); resolving
     with the checkbox resolves both.
   - Screenshots of the incident page and the resolve dialogs, before and after, in the PR.

## Open questions

1. **Standalone status updates from the incident page**: remove the "Add update" entry entirely,
   or keep it only when the incident has no publication? *Recommended: remove it from the
   incident page; a standalone update stays possible from **Updates & notices**, where the
   incident can still be linked. Trade-off: someone who wants a free-form notice tied to an
   unpublished incident takes one more click, but the page stops offering two ways to say the
   same thing.* The existing standalone updates tagged with this incident stay listed, read-only,
   under the block with an "Edit in Updates & notices" link.
2. **Default of "Also resolve the publication" when resolving the incident**: on, or off when
   the check is still failing? *Recommended: on in both cases; the operator resolving by hand
   has decided the incident is over, and the dialog says the dot keeps following the check.*

## Resolved open questions

1. Remove the standalone "Add update" entry from the incident page. Standalone updates stay possible from **Updates & notices**; existing standalone updates tagged with this incident stay listed read-only under the block with an "Edit in Updates & notices" link. (autopilot: recommended answer)
2. "Also resolve the publication" is checked by default when resolving the incident, whether or not the check is still failing; the dialog says the status dot keeps following the check. (autopilot: recommended answer)

## Closing the issue

This spec closes #1512. The implementing PR body **must** carry a `Closes #1512` line so the
squash-merge closes it. When the spec is archived to `specs/done/`, verify the issue is closed
and, if the merge did not close it, close it by hand:

    gh issue close 1512 --comment "Implemented by <PR or commit>; spec: <archived spec path>"
