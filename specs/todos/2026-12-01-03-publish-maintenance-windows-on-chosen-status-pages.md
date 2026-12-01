---
model: sonnet
effort: high
---

# Maintenance windows can't be published on chosen status pages, with past ones and configurable horizons

GitHub Issue: https://github.com/fclairamb/solidping/issues/1150

## Source

A self-hosted operator asks for maintenance windows to be published on status pages without retyping their dates and description as a status update: an "ongoing maintenance" section, an "upcoming maintenance" section and a "past maintenance" section, two per-page settings (how far ahead, how far back), and a "Publish on status pages" multi-select on the window.

The maintainer answered on the issue with the intended design (taken as settled below):

- On the window: a `statusPageUids` list, empty by default (nothing becomes public unless a page is picked; pages are not guessed from the window's checks, because some maintenance is internal). The page shows the window's title and description, no separate public text. Exposed in the API, dash0, MCP and the Terraform provider.
- On the page: three blocks, each shown only when non-empty: ongoing (active now, with end time), upcoming (starting in the next N days), past (ended in the last N days). Two settings `upcomingDays` and `pastDays`, 7 by default, 0 hides the block. A recurring window shows only its next occurrence in "upcoming" and its last one in "past". The per-check "Under Maintenance" badge stays.
- A "Notify subscribers" option on the window, off by default: when on, the subscribers of the selected pages are notified once, when the maintenance is published (not at start or end), through the existing subscriber notifications.

Where the report and the reply are not accurate: since v0.57.0 (spec `specs/done/2026/11/2026-11-27-06-status-page-upcoming-maintenance.md`, commit `e54a3ae4`) a public page already lists ongoing and upcoming (fixed 7 days) maintenance, always on, derived from the page's checks. So a window does not "only appear while it runs"; it appears ahead of time, but only when it targets a check or group the page shows, and with no "past" block, no setting and no notification.

## Problem

- `server/internal/handlers/statuspages/upcoming_maintenance.go:41` (`loadUpcomingMaintenance`) walks the page's resources and collects every window targeting one of them (`ListMaintenanceWindowsForCheck` / `ListMaintenanceWindowsForCheckGroup`). Publication is implicit: no way to keep an internal window off a page, nor to publish a window on a page that doesn't show its checks.
- `upcoming_maintenance.go:15`: the horizon is a fixed 7 days; `buildUpcomingMaintenance` (line 88) mixes active and upcoming occurrences in one list, expands up to 3 occurrences per window (a daily window yields up to 3 rows, line 20), and drops anything already ended: there is no past block.
- `server/internal/db/models/maintenance_window.go:10`: the window has no page link and no notify flag. `server/internal/db/models/status_page.go:80`: the page has no horizon settings.
- `web/status0/src/components/shared/upcoming-maintenance.tsx:25` renders the single combined list (`page.upcomingMaintenance`, `status-page-view.tsx:696`).
- Subscriber notifications only fan out from status updates (`server/internal/handlers/statusupdates/service.go:494` -> `statussubscribers/notifier.go:47`); nothing notifies for a maintenance window.

## Why a spec

- A DB migration (join table, window and page columns, a backfill).
- New API fields on two resources, OpenAPI, MCP, `sp apply` manifests and the Terraform provider.
- A product decision on the existing always-on behaviour (open question 1).
- Several subsystems: status pages, maintenance windows, subscriber notifications, dash0, status0.

## Proposal

### Data model (new migration pair, SQLite and Postgres, next `NNN`; `045` is tagged)

- Table `maintenance_window_status_pages (maintenance_window_uid, status_page_uid, created_at)`, PK on both, FKs with `ON DELETE CASCADE` on both sides, index on `status_page_uid`. Org consistency is enforced in the service (both rows of the same org).
- `maintenance_windows.notify_subscribers BOOLEAN NOT NULL DEFAULT FALSE` and `maintenance_windows.subscribers_notified_at` (nullable timestamp, the "notified once" marker).
- `status_pages.maintenance_upcoming_days INTEGER NOT NULL DEFAULT 7` and `status_pages.maintenance_past_days INTEGER NOT NULL DEFAULT 7`, validated `0..90`. No bun `default:` tag (see the comment at `status_page.go:111` on zero values).
- Backfill per open question 1.

### API (camelCase, `$uid` paths)

- Maintenance window create/update/get/list: `statusPageUids: string[]` (replace semantics on PATCH when present), `notifySubscribers: bool`. Validation: every UID is a page of the same org, else `VALIDATION_ERROR`.
- Status page create/update/get: `maintenanceUpcomingDays`, `maintenancePastDays`.
- Public view (`ViewStatusPage`, `service.go:2846`): replace `upcomingMaintenance` with `maintenance: { ongoing: [], upcoming: [], past: [] }` of `PublicMaintenance`. Keep emitting `upcomingMaintenance` (ongoing + upcoming) for one minor version so a cached old status0 bundle keeps working, then drop it.
- OpenAPI (`server/internal/app/openapi/openapi.yaml`) and generated docs updated; MCP maintenance tools (`server/internal/mcp/tools_maintenance.go`) take and return the two new window fields; `sp apply` manifests (`handlers/manifestapply/service.go`, `export.go`) carry the page list by page slug.

### Selection (rewrite `upcoming_maintenance.go`)

- Windows: those linked to the page through the join table (one query by page UID), not deleted.
- Ongoing: occurrence with `start <= now < end`. Upcoming: the window's next occurrence starting in `(now, now + upcomingDays]`, at most one per window. Past: the window's last occurrence that ended in `[now - pastDays, now)`, at most one per window. A non-recurring window is its single occurrence. Add a `models.PreviousOccurrence(window, now)` helper next to `NextOccurrences` (`maintenance_window.go:165`) with table tests (daily, weekly, monthly clamp, `recurrenceEnd`).
- `upcomingDays = 0` / `pastDays = 0` hide their block; ongoing is always shown.
- `affectedResources` keeps the page's public names of the window's targets that the page shows (may be empty: a window published on a page that shows none of its checks is legitimate).
- Cap each block at 10 entries. Memo: invalidate the page memo on window create/update/delete and on the link changes (`memo_invalidation.go`).

### Subscriber notification

- When a window is saved with `notifySubscribers = true`, at least one page, `subscribers_notified_at IS NULL` and an occurrence not yet ended: set `subscribers_notified_at` and notify the subscribers of each linked page once, through `statussubscribers` (add a maintenance mail kind next to `mailKindForUpdate`, `notifier.go:299`, localized like the others). Pages added later to an already-notified window are not notified (documented). Editing the dates does not re-notify.

### dash0

- Maintenance window form (`routes/orgs/$org/maintenance-windows.new.tsx`, `.edit.tsx`): a "Publish on status pages" multi-select (`data-testid="maintenance-status-pages"`) and a "Notify subscribers" switch (`maintenance-notify-subscribers`), disabled while no page is picked; detail page lists the pages.
- Status page edit (`status-pages.$statusPageUid.edit.tsx`): two number inputs (`status-page-maintenance-upcoming-days`, `-past-days`) with the "0 hides the block" hint.
- i18n in every dash0 locale.

### status0

- Replace `UpcomingMaintenance` with three blocks (`maintenance-ongoing`, `maintenance-upcoming`, `maintenance-past` test ids), each hidden when empty; ongoing shows the end time, past shows the range in the past tense. Locale keys in all five `status.json`. Plain-text description stays.

### Tests

- Go: selection table tests (explicit link required, internal window never shown, recurring window gives one row per block, horizons and 0, past window), API validation (foreign-org page UID rejected), migration backfill test, notify-once test (second save does not re-notify, fake notifier).
- Playwright dash0: pick a page on a window, set the page horizons. status0: the three blocks render from a mocked public response.
- Docs: status pages and maintenance windows pages in `web/docs/`, changelog entry.

### Out of this repo

- Terraform provider: `status_page_uids` and `notify_subscribers` on `solidping_maintenance_window`, the two days on `solidping_status_page`. File it on the provider repo once this ships.

## Open questions

1. **What happens to the windows pages show today (implicit, since v0.57.0)?** Recommended: make the explicit link the only source, and have the migration backfill it: every not-yet-ended window is linked to every page that currently shows one of its targeted checks or groups. Upgrading changes nothing visible, and from then on new windows appear only where they are picked. Trade-off: a window created after the upgrade targeting a check of a page is no longer announced there unless the page is picked (the behaviour the maintainer asked for); keeping the implicit rule as a fallback would avoid that but makes internal windows impossible to hide.
2. **Backfilled windows and notification.** Recommended: backfilled links never notify (`notify_subscribers` stays false). Trade-off: none worth a knob.
3. **Default of the two settings on existing pages.** Recommended: 7 and 7, as the maintainer wrote. Trade-off: the past block appears on every page after the upgrade when a window ended in the last week; 0 for past on existing pages would avoid that surprise but diverges from new pages.

## Closing the issue

This spec closes #1150. The implementing PR body **must** carry a `Closes #1150` line so the squash-merge closes it. The issue was already closed when this spec was written (the spec tracks it); when the spec is archived to `specs/done/`, verify it is still closed and, if it was reopened, close it by hand:

    gh issue close 1150 --comment "Implemented by <PR or commit>; spec: <archived spec path>"

## Resolved open questions

1. Make the explicit window↔status-page link the only source; the migration backfills it, linking every not-yet-ended window to every page that currently shows one of its targeted checks or groups. (autopilot: recommended answer)
2. Backfilled links never notify subscribers (`notify_subscribers` stays false). (autopilot: recommended answer)
3. Both horizons default to 7 days, on existing and new pages. (autopilot: recommended answer)
