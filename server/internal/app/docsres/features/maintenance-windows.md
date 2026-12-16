# Maintenance Windows

> Maintenance windows let you **suppress alerts during planned work** — deployments, upgrades, infrastructure changes — so your team isn't paged for downtime you already know about. While a window is active, failing checks in scope do not create incidents or send notifications.

## Defining a Window

| Setting | Description |
|---------|-------------|
| Title / Description | What the maintenance is for |
| Start At / End At | When the window opens and closes |
| Recurrence | `none`, `daily`, `weekly`, or `monthly` |
| Recurrence End | Optional date after which the recurrence stops |

A one-time window uses `recurrence: none`. Recurring windows are **anchored to `Start At`** and repeat the same slot (length `End At − Start At`) on the chosen cadence until the recurrence end (or indefinitely):

- **daily** — repeats `Start At`'s time-of-day every day.
- **weekly** — repeats on `Start At`'s weekday.
- **monthly** — repeats on `Start At`'s day-of-month. On shorter months the day is **clamped to the last day**: a monthly window anchored on the 31st runs on Feb 28 (29 in a leap year), Mar 31, Apr 30, and so on — it never drifts onto the wrong day.

Recurring times are anchored in UTC (they shift by an hour in local time across daylight-saving changes).

### Response fields

Every maintenance window returned by the API also carries two read-only, server-computed fields:

| Field | Description |
|-------|-------------|
| `status` | Lifecycle right now: `active`, `upcoming`, or `past` |
| `nextOccurrences` | The next concrete activations (`startAt`/`endAt` pairs, RFC3339 UTC) — the currently-active one first |

## Scope

A maintenance window can apply to:

- **Specific checks** — only the listed checks are suppressed
- **Check groups** — every check in the group is suppressed
- **The whole organization** — when no checks or groups are attached, all checks are suppressed

## Publishing on status pages

A window is **internal by default**: nothing becomes public unless you pick a
status page. Choose the pages in the "Publish on status pages" multi-select of
the window form (API: `statusPageUids`, the dashboard, the MCP tools, the
`sp apply` manifest by page slug `statusPages`, and the Terraform provider). The page shows the
window's own title and description, so keep internal notes out of them. Pages
are never guessed from the window's checks, and a window can be published on a
page that shows none of its checks.

Each selected page lists the window in an **ongoing**, **upcoming** or **past**
block, depending on the page's two horizons (`maintenanceUpcomingDays` and
`maintenancePastDays`, 7 days by default, `0` hides the block). A recurring
window appears once per block. See [Status pages](https://solidping.io/docs/features/status-pages.md#maintenance).

| Field | Description |
|-------|-------------|
| `statusPageUids` | The pages the window is published on. Empty = internal. On update, passing the list replaces it |
| `notifySubscribers` | Off by default. When on, the subscribers of the selected pages are mailed **once**, when the window is published (not at start or end) |

The one-time notification is sent when the window is saved with `notifySubscribers`
on, at least one page and an occurrence that has not ended. Editing the dates
does not notify again, and a page added later to an already-notified window is
not notified.

Upgrading from a version that announced windows implicitly: the migration links
every not-yet-ended window to the pages that were already showing it, so nothing
changes on screen, and those links never notify. From then on a new window only
appears where you pick it.

## Behavior

When a check fails while a window covering it is active, SolidPing **skips incident processing entirely** — no incident is opened, escalated, or notified. Results are still recorded, so your history and uptime metrics remain accurate; you simply won't be paged. Each result is tagged as recorded during maintenance: status pages leave those results out of their availability by default (see [Status pages](https://solidping.io/docs/features/status-pages.md#planned-maintenance-and-availability)), and an SLO can exclude them too.

### Dashboard availability

The dashboard does the same by default: the glance strips, the 24h / 7d / 30d availability tiles, and the check page strip and availability table leave maintenance probes out. A cell measured only during maintenance, or that failed only during it, is painted blue and labelled "Scheduled maintenance", so a planned failure stays visible while an unplanned outage outside the window keeps its red. Turn it off with **Exclude planned maintenance** in the organization settings (`availabilityExcludeMaintenance` in `PATCH /api/v1/orgs/:org/settings`, stored as the `availability.exclude_maintenance` parameter) to see raw numbers. Badges and the uptime report email follow the same setting: a badge's uptime bar and the report's daily strip paint a maintenance day blue, and their percentages leave those probes out. Status pages and SLOs keep their own setting, since their numbers are often published or contractual.

Windows can be listed by status (`active`, `upcoming`, `past`) from the dashboard or API, making it easy to see what is currently silenced and what is scheduled.
