---
sidebar_position: 21
title: Evidence pack
---

# Evidence pack

At audit time you collect evidence about availability, incident handling,
changes and access: screenshots, report emails, API calls. The evidence pack
gathers all of it, for a period you choose, in one zip an auditor can read
offline. It is available on every plan and in every deployment mode.

Open it from **Organization > Compliance** (or the *Compliance* button of the
[access review](./access-review.md) page). Pick last quarter (the default), last
month, last year or a custom range, then **Download evidence pack**. Only
organization owners and admins can generate one.

## What is in the zip

Every HTML file is self-contained (inline CSS, no script, no external
request) and prints well: use your browser's "Print to PDF" if you need a PDF.
CSV timestamps are UTC, RFC 3339, and every cell that a spreadsheet could read
as a formula is neutralized.

The last two columns are the ISO 27001:2022 Annex A controls and the SOC 2
Trust Services Criteria each file gives evidence for; `README.html` lists them
too. [Using SolidPing for ISO 27001 and SOC 2](../guides/iso-27001-soc-2.md)
maps them to the features behind them.

| File | Content | Annex A | SOC 2 |
|---|---|---|---|
| `README.html` | What the pack is, the period, who generated it, the files and the controls they support. | | |
| `availability.html` | The [uptime report](./slos.md) (the one that can be emailed on a schedule) of the period, org-wide: per-check availability (every check, not only the 50 worst), SLO attainment and error budgets, incident summary. | 5.30, 8.16 | CC7.2, A1.1, A1.2 |
| `incidents.csv` | One row per incident overlapping the period: check, state, opened, acknowledged and resolved times and by whom, durations, whether it has a post-mortem. | 5.24 to 5.27 | CC7.3, CC7.4, CC7.5 |
| `incidents.html` | Period insights (count, median and p90 time to acknowledge and to resolve), then each incident with its timeline and its post-mortem. | 5.24 to 5.27 | CC7.3, CC7.4, CC7.5 |
| `postmortems/<incident-uid>.md` | Each post-mortem as stored, with a short header. | 5.27 | CC7.5 |
| `audit-log.csv` | The [audit log](./audit-log.md) of the period: the same CSV as the export, same columns, same redaction. | 8.15 | CC7.2 |
| `changes.csv` | Check versions created in the period (with their origin: user, API, apply, MCP, system...) and the maintenance windows overlapping it. A `kind` column tells them apart. | 8.32 | CC8.1 |
| `inventory.csv` | The checks as they are now: type, target, interval, regions, labels, enabled, alert routing (escalation policy and channels by name). | 5.30, 8.16 | CC7.2, A1.1 |
| `access-review.csv` | The [access review](./access-review.md) as it is now, plus the date and author of the last completed review. | 5.18 | CC6.1, CC6.2, CC6.3 |
| `coverage.csv` | [Monitoring coverage](./monitoring-coverage.md), one row per finding with a `kind` column: `check_routing` (every enabled check: `paged` when its effective escalation policy reaches a person, `channel_only` when only a shared channel gets the alert, `none` when nobody is alerted), `policy_gap` (each gap of an escalation policy: no step, empty step, user or schedule gone, empty or not yet started schedule, integration off, severity without a person channel; `ok` when none), `member` (`covered` or `unreached` by every policy, with channel types only) and `check_disabled` (each interval a check was disabled during the period, with who disabled and enabled it). | 5.24, 8.16 | CC7.2, CC7.3 |
| `manifest.json` | The period, when and by whom the pack was generated, the product version, the audit log retention and, for every other file, its size and SHA-256. Written last. | | |

`inventory.csv`, `access-review.csv` and the routing, policy and member rows of
`coverage.csv` are a snapshot taken when the pack is generated, not at the end
of the period; `README.html` says so. The disabled intervals of `coverage.csv`
are read from the check versions: only the last 100 versions of a check are
kept, so a check whose oldest kept version is inside the period is marked
"history truncated" and the time before it is not counted, and a check deleted
during the period is not listed.

## Audit log retention

*Since v0.70.*

`manifest.json` states the [audit log retention](./audit-log.md#keeping-your-organizations-audit-log-longer)
that applied when the pack was generated:

```json
"auditRetention": {
  "days": 730,
  "source": "organization",
  "keptForever": false,
  "horizon": "2024-12-16T09:00:00Z",
  "coversPeriod": true
}
```

`source` is `organization` when an owner raised the retention, `server` when
the server window applies. `horizon` is the generation time minus `days` (null
when events are kept for ever). `coversPeriod` is false when the period starts
before the horizon: part of the period's audit log was already deleted, and
`README.html` then says so in a visible paragraph with the horizon date. The
Compliance page shows the same warning before you generate the pack.

The manifest states the retention at generation time. A change of retention
during the period is in `audit-log.csv` as an `org.audit_retention.changed`
row.

## How secrets are kept out

- `inventory.csv` carries the **target** only, never a check's configuration.
  Targets are sanitized: the userinfo of a URL is removed
  (`https://user:pass@host` becomes `https://host`), the fragment is dropped
  and every query parameter value is replaced with `REDACTED` (names are kept).
  Connection strings such as `postgres://...` or `redis://...` get the same
  treatment.
- The audit log keeps its redaction.
- Post-mortems are exported as the organization wrote them: do not put
  credentials in a post-mortem.

## Integrity

`manifest.json` lists the size and SHA-256 of every other file, so a file
altered after the download no longer matches. The pack is streamed: if
generation fails after the first byte, the download is cut and the manifest is
missing, so an incomplete pack is visible. Generating a pack is recorded as an
`org.evidence_pack.generated` event with the period and the hashes of the
files (never their content), written once every file is hashed, just before
the manifest. The pack is not signed.

## API

```
GET /api/v1/orgs/{org}/evidence-pack?from=2026-07-01&to=2026-10-01&timezone=Europe/Paris
```

- `from` (included) and `to` (excluded) are RFC 3339 timestamps or plain dates
  read in `timezone` (default UTC). Both are required, `from` must be before
  `to`, at most 366 days apart; `to` is clamped to now. Otherwise the answer is
  `400 VALIDATION_ERROR`.
- The answer is `application/zip`, named
  `solidping-evidence-<org>-<from>-<to>.zip`. Non-admins get `403`.
- The request is exempt from the request timeout.

To read these files as JSON on a schedule, with a read-only token that
reaches nothing else, see the [evidence API](./evidence-api.md).

## Not included

PDF output, scoping a pack to a label or a group, mailing packs from a report
schedule and signing the zip are not available yet.
