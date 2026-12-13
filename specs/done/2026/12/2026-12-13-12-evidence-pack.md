# Evidence pack per period for audits

Issue: #1434. Depends on #1435 (audit log export as CSV): implement that first and reuse its
CSV writer here.

## Problem

At audit time, a customer collects evidence about availability, incident handling, changes and
access by hand: screenshots, report emails, API calls. Auditors want one consistent package per
period (ISO 27001 Annex A 5.18 access rights, 5.24–5.27 incident management, 5.30 ICT readiness,
8.15 logging, 8.16 monitoring, 8.32 change management).

Almost all of the data and rendering already exist: the uptime report builder
(`server/internal/uptimereport`), incident insights (`server/internal/incidentinsights`, MTTA and
MTTR), post-mortems (`incidents.postmortem`), the audit log (`events`), check versions
(`check_versions`, with their `origin`), maintenance windows, and the access review report
(`server/internal/handlers/accessreview`, spec 2026-12-13-11).

## Proposal

### API

`GET /api/v1/orgs/:org/evidence-pack?from=<RFC 3339 date>&to=<RFC 3339 date>`

- Org admins only (same middleware chain as `/orgs/:org/access-review`).
- `from` is inclusive, `to` exclusive. Both required. `to - from` at most 366 days, `from < to`,
  `to` not after now (clamped to now). Otherwise `400 VALIDATION_ERROR`.
- Optional `timezone` (IANA name, default the org's timezone, else UTC): used to read `from`/`to`
  given as plain dates and to label the period in the HTML. CSV timestamps are always UTC,
  RFC 3339.
- Response: `application/zip`, `Content-Disposition: attachment;
  filename="solidping-evidence-<org>-<from>-<to>.zip"`, streamed with `archive/zip` straight to
  the response. No background job, no file storage. Each file is hashed (SHA-256) while it is
  written; `manifest.json` is written last.
- Errors found before the first byte is written return the usual JSON error. A failure after
  streaming started aborts the response (truncated zip, logged): the manifest is missing, so the
  pack is visibly incomplete.

### Content of the zip

All HTML files are self-contained (inline CSS, no script, no external request), printable, and
reuse the look of the uptime report email. No PDF: the browser's "Print to PDF" covers it.

| File | Content |
|---|---|
| `README.html` | What the pack is, the period, the org, who generated it, the list of files with one line each, and which Annex A controls each file supports. |
| `availability.html` | The uptime report for the period, org-wide: per-check availability, SLO attainment and error budgets, incident summary. Built by `uptimereport.Builder` (see below). |
| `incidents.csv` | One row per incident that overlaps the period: uid, check, severity, opened at, acknowledged at and by, resolved at and by, duration, time to acknowledge, time to resolve, has post-mortem. |
| `incidents.html` | Period insights (count, MTTA, MTTR, from `incidentinsights.Compute`) then each incident with its timeline and its post-mortem rendered from markdown. |
| `postmortems/<incident-uid>.md` | Each post-mortem as stored, with a short header (incident, check, dates, last edited by and at). |
| `audit-log.csv` | Audit events of the period, exactly the CSV of #1435 (same columns, same redaction). |
| `changes.csv` | Check versions created in the period (time, check, version, origin `user`/`api`/`apply`/`mcp`/`system`/`ai_*`, status, actor), then maintenance windows that overlap the period (start, end, scope, created by). A `kind` column tells them apart. |
| `inventory.csv` | Checks as they are now: uid, name, type, target, interval, regions, labels, enabled, alert routing (escalation policy / channels by name). Never the config. |
| `access-review.csv` | The access review as it is now (the CSV of spec 2026-12-13-11), plus the date and author of the last completed review. |
| `manifest.json` | `period` (`from`, `to`, `timezone`), `generatedAt`, `generatedBy` (user uid and email), `organization` (uid, slug), `solidpingVersion`, `commit`, and `files`: `[{ "name", "bytes", "sha256" }]`. |

`inventory.csv` and `access-review.csv` are a snapshot at generation time, not at the end of the
period: `README.html` says so.

### Secrets

- `inventory.csv` carries the target only, never the config. Targets are sanitized: URL userinfo
  removed (`https://user:pass@host` → `https://host`), query parameter values replaced with
  `REDACTED` (names kept), same for connection-string style targets (`postgres://…`, `redis://…`).
- The audit log keeps the redaction of `audit.Redact`. Post-mortems are exported as written by
  the org.
- A test feeds a check with a basic-auth URL, a token query parameter and a sealed config key,
  and asserts that none of the secret values appear in any file of the zip.

### Reusing the uptime report builder

`uptimereport.Builder.Build` takes a `*models.ReportSchedule`. Add a builder entry that takes an
org-wide scope and an explicit window (`slo.Window` from `from`/`to`), so that the scheduled
email, its test send and the pack share one code path. The pack renders it in the generating
user's locale with a template variant without the email chrome (no unsubscribe link, no
"manage this report").

The per-check table cap of the email (`maxCheckRows = 50`) does not apply to the pack: it lists
every check.

### Audit event

Generating a pack writes `org.evidence_pack.generated` with `from`, `to` and the file hashes
of the manifest (not the content). It is written before streaming starts.

### Dashboard

Organization → **Compliance**, a small page next to the access review (or the access review
page gains a sibling section; whichever fits the existing organization navigation):

- Period picker: last month, last quarter, last year, custom range. Defaults to last quarter.
- "Download evidence pack" button (a plain link to the endpoint, so the browser downloads it).
- One line per file of the pack saying what it contains.
- Admins only; others get "Permission Denied".
- Usable on mobile.

### Availability

Every plan and deployment mode, no entitlement.

### Docs

New page `web/docs/docs/features/evidence-pack.md` (what is in it, which control each file
supports, how secrets are kept out), linked from the audit log and access review pages and from
the ISO 27001 mapping of #1432 when it exists. API reference via `openapi.yaml`.

## Non-goals

- PDF output.
- Attaching packs to report schedules or mailing them (later, if asked).
- Scoping a pack to a label or a check group: v1 is org-wide.
- Signing the zip. The manifest hashes plus the audit event are the integrity story for now.

## Acceptance Criteria

- [ ] `GET /api/v1/orgs/:org/evidence-pack` streams a zip with every file listed above; a
      non-admin gets 403, a bad range 400.
- [ ] `manifest.json` lists every other file with its size and a SHA-256 that matches the content.
- [ ] `availability.html` matches the uptime report numbers of the same window (test against the
      builder used by the scheduled report) and lists every check, not 50.
- [ ] `incidents.csv` and `incidents.html` cover incidents overlapping the period, with
      acknowledged/resolved actors and MTTA/MTTR from `incidentinsights`.
- [ ] `audit-log.csv` is byte-identical to the #1435 export of the same range.
- [ ] `changes.csv` contains the check versions and maintenance windows of the period, with origin.
- [ ] The secrets test above passes.
- [ ] HTML files load no external resource (test asserts no `http://`/`https://` in `src`/`href`
      attributes other than links in post-mortem content).
- [ ] Generating a pack writes `org.evidence_pack.generated`.
- [ ] Dashboard page with period presets and download button, admin only, mobile friendly; a
      Playwright test downloads a pack and checks the file list.
- [ ] Docs page and `openapi.yaml` updated; `CHANGELOG.md` entry.
- [ ] Works on SQLite and Postgres.
