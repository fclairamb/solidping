---
sidebar_position: 22
title: Monitoring coverage
---

# Monitoring coverage

*Since v0.70.*

A check that alerts nobody fails in silence: no escalation policy, a policy
whose only step targets a schedule with nobody in it, a member that no policy
ever pages. The monitoring coverage report answers "which of my checks would
alert nobody?" for the whole organization, and how long checks stayed
disabled over a period. Auditors ask for the same thing (SOC 2 CC7.2,
ISO 27001 A.5.24 and A.8.16).

Open it from **Organization > Compliance**, under the
[evidence pack](./evidence-pack.md) card. The period picker at the top of the
page drives both: changing it refetches the report. Only organization owners
and admins can read it; another member gets "Permission Denied".

![The Monitoring coverage section of the Compliance page](/img/features/monitoring-coverage.webp)

## Snapshot and period

The check routing, the escalation policy gaps and the members are the
configuration **as it is now**, a snapshot taken when the report is read, like
`inventory.csv` of the evidence pack. Only the disabled checks cover the
**period** you picked.

## The four sections

Four tiles sum the report up; a tile is green when its count is zero. When
every count is zero, the page says so in one sentence. Each list below them is
open when it holds findings, links each finding to the page that fixes it, and
shows its first 50 rows behind a **Show all** button.

### Checks that alert nobody

For each enabled check, `routing` is one of:

| Value | Meaning |
|---|---|
| `paged` | The effective policy has at least one step that reaches a person (see below) |
| `channel_only` | No effective policy reaches a person, but the check has at least one enabled channel: a shared channel gets the alert, nobody is paged, nothing escalates |
| `none` | Neither: an incident on this check alerts nobody |

A policy whose steps reach only an integration also gives `channel_only`. The
effective policy is the check's own, then its group's, then the organization
default; a deleted policy is skipped. The reason of a check that is not paged
is `no_policy` (no level names a live policy), `policy_reaches_nobody` (the
effective policy reaches no one) or `policy_reaches_no_person` (it reaches
only an integration).

The list shows the `none` checks. Below it, **Checks that only post to a
channel** lists the `channel_only` ones with their channels: a channel is
told, nobody is paged. When the organization has no escalation policy at all,
one callout says so above the list, with a link to create one.

Disabled checks are not listed here: they are in the last section.

### Escalation policy gaps

For each live policy, a list of gaps, each with its step (numbered from 1;
`0` for the whole policy) and a kind:

| Kind | When |
|---|---|
| `no_steps` | The policy has no step |
| `empty_step` | A step has no target |
| `user_gone` | A `user` target whose user is deleted or no longer a member of the org |
| `schedule_gone` | A `schedule` target whose schedule is deleted |
| `schedule_empty` | A schedule whose roster has no live member |
| `schedule_not_started` | A schedule whose `start_at` is in the future |
| `integration_off` | A `connection` target whose integration is deleted or disabled |
| `severity_skips_people` | A step whose severity has no person channel, with person targets |

Plus per policy: `reachesPerson` (at least one step reaches a live member),
`reachesAnyone` (a person or an enabled integration), `usedBy` (`checks`,
`groups`, `orgDefault`), and `unused` when nothing uses it. Unused policies
are listed at the end, muted.

An on-call schedule is one rotation that always resolves to somebody once it
has started and has a live roster: it has no hole in time. The holes are
`schedule_empty`, `schedule_not_started` and `schedule_gone`, reported as of
now.

### Members no policy reaches

For each member: `coveredBy` (`org_default`, `some_checks`, `none`), the
channel types (never a phone number or a chat id) and `emailFallbackOnly`.
`unreached` is true when `coveredBy` is `none`; `hasUnusedMethods` marks an
unreached member who has set up a personal channel besides email, which no
policy ever uses. The list shows the unreached members with their channels and
an **Email only** badge, and links to their paging setup.

### Checks disabled in the period

For each check that was disabled at any moment of the period: the total time
off, a **Still disabled** badge when it is, and each interval with who
disabled and who enabled it (an email, or the origin of the change when there
is no user). An interval that started before the period is cut at its start,
and then who disabled it is not known.

Two limits:

- Only 100 versions are kept per check. When the oldest kept version is inside
  the period, the row says "History before *date* is not available"
  (`historyTruncated`, `historyStartsAt`) and the time before that version is
  not counted.
- A check deleted during the period is not listed: its versions go with it.

A maintenance window is not "disabled": it is in `changes.csv` of the evidence
pack.

## API

```bash
curl -H "Authorization: Bearer $TOKEN" \
  "https://solidping.example.com/api/v1/orgs/acme/monitoring-coverage?from=2026-07-01&to=2026-10-01&timezone=Europe/Paris"
```

- `from` (included) and `to` (excluded) are RFC 3339 timestamps or plain dates
  read in `timezone` (default UTC), at most 366 days apart; `to` is clamped to
  now. Both default to the last 90 days.
- `section=checks|policies|members|disabledChecks` returns the period, the
  summary and that one list.
- `format=csv` returns the whole report as `coverage.csv`, byte for byte the
  file of the evidence pack for the same period. The **Download CSV** button
  of the page uses it.
- Reading the report is not an audit event. Non-admins get `403`.

## CSV columns

`coverage.csv` has one row per finding:
`kind`, `subject_uid`, `subject_name`, `status`, `detail`, `from`, `to`,
`seconds`, `actor`.

| `kind` | Rows | `status` |
|---|---|---|
| `check_routing` | One per enabled check, every check so an auditor can sample from the full list | `paged`, `channel_only`, `none` |
| `policy_gap` | One per gap; a policy without gap gets one row | the gap kind, or `ok` |
| `member` | One per member | `covered`, `unreached` |
| `check_disabled` | One per disabled interval, with `from`, `to`, `seconds` and the `actor` who disabled it | `disabled` |

Timestamps are UTC, RFC 3339, and every cell a spreadsheet could read as a
formula is neutralized.
