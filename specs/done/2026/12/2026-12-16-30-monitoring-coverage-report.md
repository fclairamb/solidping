---
model: fable
effort: high
---

# Nothing shows which checks alert nobody: a monitoring coverage report

GitHub Issue: https://github.com/fclairamb/solidping/issues/1444

Part 1 of five for #1444:

| Part | Spec | Content |
|---|---|---|
| 1 | this one | The coverage computation, its API, `coverage.csv` in the evidence pack |
| 2 | `2026-12-16-31-dash0-monitoring-coverage.md` | The dashboard section and the docs |
| 3 | `2026-12-16-32-org-audit-retention.md` | Audit retention per organization |
| 4 | `2026-12-16-33-evidence-api-token.md` | A read-only evidence token and the evidence API |
| 5 | `2026-12-16-34-compliance-control-mapping-docs.md` | ISO 27001 and SOC 2 mapping page |

Parts 1, 3 and 5 are independent. Part 2 needs part 1. Part 4 is better after part 1 (it
exposes the report to the token) but does not need it.

## Source

Issue #1444 §2, "Monitoring coverage report (CC7.2)". Auditors sample "every production
system is monitored and every alert reaches someone".

## Problem

An organization cannot answer "which of my checks would alert nobody?" without opening each
check. The pieces exist but nothing assembles them:

- `jobtypes.ResolveEscalationPolicyUID` (`server/internal/jobs/jobtypes/escalation_policy_resolve.go:32`)
  resolves the policy of one check (check, then its groups, then the org default), at
  incident time only.
- `jobtypes.IncidentChannels` (`server/internal/jobs/jobtypes/incident_check.go:110`) lists
  the channels a check incident reaches (`ListChannelsForCheck`).
- `escalationcoverage.Compute` (`server/internal/escalationcoverage/coverage.go:39`) says
  whether a policy pages one member. It is called per user, from "My alerts" and the
  Telegram link callback.
- `GET /orgs/:org/members/coverage` (`server/internal/handlers/members/coverage.go:50`)
  lists each member's channel types and the `emailFallbackOnly` flag.
- `inventory.csv` of the evidence pack (`server/internal/handlers/evidencepack/exports.go:248`)
  prints the check's own policy and channels, not the inherited policy, and does not say
  whether the policy reaches anyone.

Nothing reports how long a check stayed disabled during a period either.

## Why a spec

A new computation that must agree with the escalation fan-out, a new endpoint, a new file in
the evidence pack, and a definition of "reaches someone" that an auditor will read.

## Proposal

### 1. Package

`server/internal/monitoringcoverage`: a pure computation over `db.Service`, no HTTP, like
`escalationcoverage`. One entry point:

```go
func Build(ctx context.Context, dbSvc db.Service, orgUID string, period Period, now time.Time) (*Report, error)
```

It loads the org's checks (not internal, not deleted), groups, policies, steps, targets,
schedules with their rosters, severities, integrations and members **once**, then computes
in memory. No query per check.

`escalationcoverage.Compute` runs its queries again for every user. Add
`escalationcoverage.ComputeAll(ctx, dbSvc, orgUID) (map[userUID]*Paging, error)` that loads
once, and make `Compute` a wrapper around the same matching code. The comment that ties
`targetMatcher` to `fanOutWithSeverity` stays true: one matcher, two callers.

### 2. What the report contains

Four sections. Sections 2.1 to 2.3 describe the configuration **as it is now** (a snapshot,
like `inventory.csv`). Section 2.4 covers the **period**.

#### 2.1 Check routing

For each enabled check, `routing` is one of:

| Value | Meaning |
|---|---|
| `paged` | The effective policy has at least one step that reaches a person (see 2.2) |
| `channel_only` | No effective policy reaches a person, but the check has at least one enabled channel (`ListChannelsForCheck`): a shared channel gets the alert, nobody is paged, nothing escalates |
| `none` | Neither: an incident on this check alerts nobody |

Fields: `checkUid`, `name`, `type`, `routing`, `policyUid`, `policyName`, `policySource`
(`check`, `group`, `org_default`, empty), `channels` (names), `reason` (for `none` and
`channel_only`: `no_policy`, `policy_reaches_nobody`).

The effective policy is resolved with the same precedence as
`ResolveEscalationPolicyUID`, including "a soft-deleted policy is ignored and the chain
continues". Extract the precedence into a function both can call with preloaded data, or
test the two against the same fixtures (see Tests): they must not drift.

Disabled checks are not listed here: they are in 2.4.

#### 2.2 Escalation policy gaps

For each live policy, a list of `gaps`, each with `step` (position), `kind` and a `detail`:

| Kind | When |
|---|---|
| `no_steps` | The policy has no step |
| `empty_step` | A step has no target |
| `user_gone` | A `user` target whose user is deleted or no longer a member of the org |
| `schedule_gone` | A `schedule` target whose schedule is deleted |
| `schedule_empty` | A schedule whose roster has no live member |
| `schedule_not_started` | A schedule whose `start_at` is in the future (`ErrScheduleNotYetActive`) |
| `integration_off` | A `connection` target whose integration is deleted or disabled |
| `severity_skips_people` | A step whose severity has no person channel, with person targets (`severityAllowsPersonTargets`, `job_escalation_step.go:422`) |

Plus per policy: `reachesPerson` (at least one step reaches a live member), `reachesAnyone`
(a person or an enabled integration), `usedBy` (`checks`, `groups`, `orgDefault`), and
`unused` when nothing uses it.

The issue lists "on-call schedule holes over the period". A schedule here is one rotation
that always resolves to somebody once it has started and has a live roster
(`server/internal/handlers/oncallschedules/resolver.go:19`): it has no hole in time. The
real holes are `schedule_empty`, `schedule_not_started` and `schedule_gone`, and they are
reported as of now. A report of who was on call over the period is out of scope.

#### 2.3 Members

For each member: `userUid`, `email`, `name`, `role`, `coveredBy` (`org_default`,
`some_checks`, `none`, from `ComputeAll`), `channels` (types only) and `emailFallbackOnly`
(same values as `members/coverage`; reuse `buildCoverage` logic, do not copy it).

`unreached` is true when `coveredBy` is `none`. The issue's wording ("members whose personal
notification methods no escalation policy reaches") is the subset with at least one personal
channel besides email: mark it `hasUnusedMethods`.

Contact values (phone numbers, chat ids) never appear, as in `members/coverage`.

#### 2.4 Checks disabled during the period

For each check that was disabled at any moment of `[from, to)`:
`checkUid`, `name`, `disabledSeconds`, `currentlyDisabled`, and `intervals`: `from`, `to`
(null when still disabled), `disabledBy`, `enabledBy` (email, or the version origin when
there is no user).

Source: the check's versions. Every snapshot carries `enabled`
(`server/internal/checkversion/snapshot.go:43`), and a version has an author and an origin.
The state at `from` is the last version before `from`; with no version before `from`, the
check's `created_at` and its first version. Confirm with a test that a toggle of `enabled`
alone records a version. If it does not, fix that here.

Two limits to state in the output (`notes` on the row) and in the docs:

- Only 100 versions are kept per check (`models.CheckVersionRetention`). When the oldest
  kept version is after `from`, the row carries `historyTruncated: true` and the time before
  that version is not counted.
- A check deleted during the period is not listed: its versions go with it.

A maintenance window is not "disabled": it is already in `changes.csv`.

#### 2.5 Summary

`checks`, `checksPaged`, `checksChannelOnly`, `checksUnrouted`, `policies`,
`policiesWithGaps`, `policiesReachingNobody`, `members`, `membersUnreached`,
`checksDisabledInPeriod`, `disabledSecondsTotal`.

### 3. API

`GET /api/v1/orgs/:org/monitoring-coverage?from=...&to=...&timezone=...`

- Org admins only, same middleware chain as `/orgs/:org/access-review`
  (`server/internal/app/server.go:1921`).
- `from`, `to`, `timezone`: same parsing and limits as the evidence pack
  (`evidencepack.ParseParams`, 366 days at most, `to` clamped to now). Both optional here:
  the default is the last 90 days.
- Response:

```json
{
  "period": { "from": "2026-09-01T00:00:00Z", "to": "2026-12-01T00:00:00Z" },
  "generatedAt": "2026-12-16T09:00:00Z",
  "summary": { "checks": 42, "checksUnrouted": 3 },
  "checks": [],
  "policies": [],
  "members": [],
  "disabledChecks": []
}
```

- `?section=checks|policies|members|disabledChecks` returns one section only. No pagination:
  an org has at most a few thousand checks and the lists are computed in memory anyway.
- Reading it records no audit event (same as the access review).
- OpenAPI entry in `server/internal/app/openapi/openapi.yaml` (the route-coverage test of
  PR #1534 fails otherwise), `make generate` for the Go client.

Sample checks: when PR #1532 has landed and samples are marked, leave them out of every
count and list them under their own `sample: true` flag. Until then, no special case.

### 4. Evidence pack

Add `coverage.csv` to the pack (`server/internal/handlers/evidencepack`), computed for the
pack's period, one row per finding, with a `kind` column like `changes.csv`:

`kind` (`check_routing`, `policy_gap`, `member`, `check_disabled`), `subject_uid`,
`subject_name`, `status`, `detail`, `from`, `to`, `seconds`, `actor`.

- `check_routing`: one row per enabled check, `status` = `paged` / `channel_only` / `none`.
  Every check, not only the unrouted ones: the auditor samples from the full list.
- `policy_gap`: one row per gap; a policy without gap gets one row with `status` = `ok`.
- `member`: one row per member, `status` = `covered` / `unreached`.
- `check_disabled`: one row per interval.

`README.html` gets a "Monitoring coverage" paragraph with the summary numbers and the
sentence that 2.1 to 2.3 are a snapshot taken when the pack was generated. The manifest
lists the file like the others. Add the file to `PACK_FILES`
(`web/dash0/src/lib/evidence-pack.ts`) with its label in every locale, and to the table of
`web/docs/docs/features/evidence-pack.md` (Annex A 5.24, 8.16) and its French translation.

## Out of scope

- The dashboard section and the feature docs: part 2.
- Who was on call at each moment of the period.
- Alert delivery proof (did the notification arrive): the incident timeline already has it.
- A scheduled coverage email.

## Tests

- Routing: a check with its own policy, one inheriting from its group, one from a group two
  levels up, one from the org default, one with a soft-deleted policy that falls through,
  one with channels only, one with nothing. Each gets the expected `routing`,
  `policySource` and `reason`.
- Agreement with the fan-out: for each fixture above, `ResolveEscalationPolicyUID` returns
  the same policy as the report.
- Each gap kind, alone, on a one-step policy; a two-step policy where step 1 is a gap and
  step 2 reaches a person is `reachesPerson: true` with one gap.
- `ComputeAll` equals `Compute` for every member of a fixture org (admin reached through
  `all_admins`, member on a schedule, member targeted directly, member reached by nothing).
- Disabled time: disabled before `from` and enabled inside; disabled inside and still
  disabled at `to`; toggled three times; never disabled (not listed, the positive control
  being the same check with one toggle). Truncated history sets `historyTruncated`.
- API: 403 for a member and a viewer, 200 for an admin, `VALIDATION_ERROR` for a bad range,
  `section` filter.
- Evidence pack: `coverage.csv` is in the zip and in the manifest with its hash; formula
  cells are neutralized (`csvsafe`).
- SQLite and Postgres both.

## Open questions

1. **Is `channel_only` a finding?** Recommended: reported, not counted as unrouted. A team
   that works from a shared chat channel is covered for many auditors, but nobody is paged,
   so it must be visible.
2. **Snapshot or history for 2.1 to 2.3?** Recommended: snapshot, stated in the pack. A
   history of routing needs policy versions, which do not exist.
3. **Viewers in the members section?** Recommended: every member, with the role shown. A
   viewer can be on a schedule.

## Resolved open questions

1. **Is `channel_only` a finding?** reported, not counted as unrouted. A team that works from a shared chat channel is covered for many auditors, but nobody is paged, so it must be visible. (autopilot: recommended answer)
2. **Snapshot or history for 2.1 to 2.3?** snapshot, stated in the pack. A history of routing needs policy versions, which do not exist. (autopilot: recommended answer)
3. **Viewers in the members section?** every member, with the role shown. A viewer can be on a schedule. (autopilot: recommended answer)

## Closing the issue

This spec does not close #1444, and neither do the five parts together: the connectors of
its §1 step 2 are not specified yet. The implementing PR body references it as
`Part of #1444`.
