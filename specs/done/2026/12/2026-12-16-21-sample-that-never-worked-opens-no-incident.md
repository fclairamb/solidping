---
model: fable
effort: high
pr: sample-checks
---

# A sample check that never worked here opens no incident: it is paused, with the reason

GitHub Issue: https://github.com/fclairamb/solidping/issues/1513

Second of three specs for #1513, delivered in one PR (`pr: sample-checks`), after
`2026-12-16-20` (which samples are seeded) and before `2026-12-16-22` (what the dashboard shows).
Server and API only. Spec `2026-12-16-23` (#1516, the setup guide) reads the marker and the
stats count defined here.

## Source

A fresh v0.43.0 install shown in a video tutorial had an active incident on a sample two
minutes after the first login, and a second one three minutes later (the frames are described
in `2026-12-16-20`). The reviewer's words: "first, of course, we have detected a problem". The
targets were ones the user did not choose, on a network we know nothing about.

The issue's first idea: "Do not open incidents (or notify) for a sample check that has never
succeeded; show it as 'could not run here' with the reason."

Done when a seeded sample that has never had a successful run on this install cannot open an
incident, send a notification or lower the dashboard's availability figure, ends up paused
with its last error kept, and a seeded sample that worked at least once behaves exactly like
any check.

## Problem

- A seeded sample is an ordinary check. `createSampleCheck`
  (`server/internal/jobs/jobtypes/job_startup.go:595-648`) inserts it with the defaults of
  `models.NewCheck` (`server/internal/db/models/check.go:714-754`): confirmation period 120 s,
  degraded detection on.
- So a sample whose target this network cannot reach goes `validating`, then `down`, and
  `handleFailure` opens an incident after two minutes
  (`server/internal/handlers/incidents/service.go:1370-1391`). The org's channels are notified
  and the dashboard banner turns red.
- The org-wide availability tile counts every result of the org
  (`db.Service.GetOrgAvailability`, read by `availabilityStats`,
  `server/internal/handlers/checks/stats.go:292-331`). Two failing samples out of eleven gave
  the 78.26 % in red of the video, on an install a few minutes old. Stopping the incident alone
  leaves that tile red.
- Nothing tells a sample from a check the user created: there is no marker on the row.
  `created_by` is NULL for a seed, but also for every check older than that column
  (`check.go:272-285`), and the slug can be renamed.
- Spec `2026-12-16-20` lowers the odds (no resolver target, no ICMP seed without the
  capability). It cannot make them zero: a corporate proxy, a country that blocks GitHub or
  Google, a container without outbound DNS in its first minutes.

## Why a spec

- It changes when an incident opens. The rule "a check never reads `down` with no incident
  behind it" holds at two places that must change together (`pickStatus`, `handleFailure`).
- A server-side pause of a check is new: no code path disables a check on its own today.
- Schema change on both engines, a new API field, and three other writers of incidents or
  status to keep consistent (degraded evaluation, maintenance path, late results).

## Proposal

### 1. The marker: `checks.sample_state`

- New nullable text column `sample_state` on `checks`, both engines, in the next migration
  file of the cycle (`wiki/conventions/migrations.md`; never edit `059_v0_69_0`). Values:

  | Value | Meaning |
  |---|---|
  | NULL | Not a sample: every existing check, every check a user or the API creates. |
  | `pending` | Seeded at first boot, has not had a successful run yet. |
  | `ok` | Seeded at first boot, has had at least one successful run. From then on an ordinary check that only carries a label. |
  | `unavailable` | Seeded at first boot, never succeeded, paused by the server (`enabled = false`). |

  Add a check constraint on the three values, and the PostgreSQL `comment on column`.
- `models.Check.SampleState *string` (or a small typed string), with `IsSample()` and
  `IsPendingSample()` helpers and constants for the three values.
- **No backfill.** Existing installs keep NULL on their seeded checks: an upgrade must not
  change how an install already in use opens incidents, and the creation events a backfill
  would read (`check.created`, source `startup_samples`) are subject to the events cleanup job,
  so it could only be partial.
- The startup job sets `pending` on the checks it seeds in the normal run mode only
  (`opts.Type == checkerdef.Default`, in `loadSamplesForChecker` / `createSampleCheck`). The
  `test` and `demo` seeds stay NULL: the E2E suite and the public demo keep their behaviour.

### 2. Incident pipeline (`server/internal/handlers/incidents/service.go`)

The live value is needed, not the claim-time snapshot: add `sample_state` to
`models.CheckLiveState` and its `Apply` (`server/internal/db/models/check_freshness.go:13-36`),
and to the column list of `TouchCheckLastResult` on both engines
(`server/internal/db/sqlite/check_freshness.go:16-58` and the PostgreSQL twin).

- **First success.** In `processCheckResult`, after `UpdateCheckStatusAndClocks` succeeded
  (`service.go:859-863`): when the check is a pending sample and the signal is a success or a
  warning (a regional issue counts as a success, as everywhere else), set `sample_state = 'ok'`
  with a guarded update (`where uid = ? and sample_state = 'pending'`) and update the in-memory
  row. Same in `establishStatusInMaintenance` for an `up` or `warning` result. This runs once
  per sample, so it costs nothing on the normal path.
- **Failure, no incident open.** For a pending sample:
  - `pickStatus` (`service.go:1297-1322`) never takes its confirmation-elapsed branch to
    `down`: the check stays `validating`;
  - `handleFailure` (`service.go:1370-1391`) never calls `createOrReopenIncident`. While
    `now < FirstFailureAt + models.SampleGracePeriod` it returns nil. On the first failing
    result at or after that instant it pauses the sample (below).
  - Both read the same predicate, so the visible status and the incident decision cannot
    disagree. In quorum mode the gate sits behind `sig.openable` like the rest of
    `handleFailure`.
- **`models.SampleGracePeriod` = 10 minutes**, a constant, not a setting. It is what lets a
  container whose network or DNS comes up late recover on its own: one success in the window
  and the sample is `ok`. A 15-minute SSL sample is decided on its second result.
- **An `ok` sample is not special.** Its failures confirm in 120 s and open an incident like
  any check: it worked from this server once, so a failure is news.
- **A late result for a paused sample** (another region's result arriving after the pause):
  `processCheckResult` returns right after the freshness prelude when the live state is
  `unavailable`. Today nothing stops a result of a disabled check from walking the pipeline.
- A manually created incident on a pending sample (incident already open) follows the existing
  path unchanged.

### 3. The pause

One method on `db.Service`, implemented on both engines, in one transaction:
`PauseUnavailableSample(ctx, checkUID, now) (paused bool, err error)`.

- Guarded update: `enabled = false`, `sample_state = 'unavailable'`, `first_failure_at = NULL`,
  `first_success_since_failure_at = NULL`, `updated_at = now`,
  `where uid = ? and sample_state = 'pending' and enabled and deleted_at is null`.
- When a row was updated, delete the check's `check_jobs` rows: the same effect as
  `reconcileCheckJobs` for a disabled check
  (`server/internal/handlers/checks/service.go:3544-3557`). No job, no further run.
- `status` is left as it is (a disabled check keeps its last status, as documented at
  `server/internal/handlers/checks/stats.go:133-137`; `Down`/`HardDown` count enabled checks
  only, so the dashboard does not count it).

After a pause, the incidents service:

- emits one audit event, new type `check.sample_unavailable`
  (`server/internal/db/models/event.go`), actor system, payload `check_uid`, `check_slug`,
  `check_name`, `check_type`, `first_failure_at`, and `error`: the failing result's
  `output.error` (`checkerdef.OutputKeyError`), cut to 500 characters;
- publishes the realtime hint for the check (`realtime.KindChecks`) so an open dashboard
  updates;
- logs one INFO line (slug, type, error).

It opens no incident, queues no notification and does not call the traceroute or AI-repair
hooks for an incident. The failing result rows stay: they are the reason the dashboard shows.

### 4. Other writers

- **Degraded evaluation** (`server/internal/handlers/degradedeval/service.go:105-155`): a
  pending sample is skipped, after the rotation stamp, next to the existing "check incident
  open" suppression. Without it, a 1-minute sample failing every run trips "5 of the last 60"
  after five minutes and opens a degraded incident before the grace period ends. A pending
  sample has no success by definition, so nothing is lost.
- **Freshness sweep**: unchanged. A pending sample that never produces a result (a split
  deployment where no worker can run it) turns to "No data" like any check: no incident, no
  notification. See Non-goals.
- **Stats**: `CheckStatsResponse` (`stats.go:138-178`) gains `samples`, the number of in-scope
  checks with a non-NULL `sample_state` (same scope as `total`), computed in
  `checkStatusStats`.
- **Org availability** (`availabilityStats`, `stats.go:292-331`): the results of a sample that
  never worked do not count in `availability24h`, `availability7d` and `availability30d`.
  - Read the UIDs of the org's checks whose `sample_state` is `pending` or `unavailable`,
    soft-deleted rows included (a delete keeps the results, and "remove the samples" must not
    bring the failures back into the figure).
  - No such check (every org but a fresh one): nothing changes and no extra query touches
    `results`.
  - Otherwise sum the same four counts (`models.AvailabilityCounts`) for those checks over the
    same windows, with a new `db.Service` method on both engines that filters on
    `check_uid in (...)` (the `results_raw_idx` / `results_aggregated_idx` indexes start with
    `organization_uid, check_uid`), and subtract them before `availabilityPct`.
  - A sample that becomes `ok` or an ordinary check counts in full again, its earlier failures
    included: from then on it is a check like the others.
  - Only this org-wide figure changes. The sample's own page, strip and badge show its
    failures as they are.

### 5. When a sample stops being one, and "try again"

In `server/internal/handlers/checks/service.go`:

- **Edit.** A write that changes the stored public config (single `PATCH`, `PUT` upsert,
  import, config-as-code apply) sets `sample_state` to NULL: it is the user's check now.
  Compare before and after, as the `dnsBaselineReset` call at `service.go:2632` already does;
  a save that leaves the config identical keeps the marker.
- **Keep.** `PATCH` accepts `"sample": false`: NULL the marker, nothing else. A no-op on a
  check that is not a sample. `"sample": true` is refused with `VALIDATION_ERROR` on field
  `sample` ("a check cannot be turned into a sample"). Add `sample` to `bulkUpdatableFields`
  (`server/internal/handlers/checks/bulk_update.go:41-47`) so `PATCH /api/v1/orgs/$org/checks`
  keeps many at once.
- **Try again.** Enabling an `unavailable` sample (`enabled: true`, single or bulk) sets it
  back to `pending`. The pause cleared the clocks, so it gets a full new grace period. The
  existing enable path recreates its jobs.
- Disabling a `pending` or `ok` sample by hand changes nothing to its marker.
- **Clone** (`cloneBuildCheck`): the clone is never a sample.
- **Export** (`ExportChecks`, config-as-code documents): the marker is not exported.

### 6. API

- `CheckResponse` (`service.go:1013`): `sample` (`true`, omitted for an ordinary check) and
  `sampleState` (`pending`, `ok` or `unavailable`, omitted for an ordinary check), on the
  single and list routes.
- `GET /api/v1/orgs/$org/checks?sample=true|false`: new filter (`ListChecksOptions`,
  `models.ListChecksFilter`, both engines). Anything else than `true` or `false` is a
  `VALIDATION_ERROR`.
- `server/internal/app/openapi/openapi.yaml`: the two response fields, the filter, the PATCH
  field, the `samples` stat. `wiki/api-specification/checks.md` and
  `wiki/api-specification/events-catalogue.md` (the new event type).
- Test mode only, for the E2E of `2026-12-16-22`: `POST /api/v1/test/checks/samples`
  (`server/internal/handlers/testapi`, registered next to the routes at
  `server/internal/app/server.go:2796-2804`) creates checks carrying a given `sampleState`;
  for `unavailable` it also inserts one failing result with a given error text and leaves the
  check disabled. Document it in `wiki/api-specification/test-and-static.md`.

## Non-goals

- No new check status. `validating` and a disabled check already say what happens.
- Nothing for ordinary checks: a check the user creates that never worked still opens its
  incident after the confirmation period.
- A pending sample that never runs is not paused. It needs a start instant that survives a
  re-enable, for a case `2026-12-16-20` already removes on a single-node install.
- No dash0 change here (`2026-12-16-22`).

## Tests

Go, with the injected clock of the incidents service. Each "no incident" assertion has its
positive control in the same test file: the same sequence on an ordinary check opens one.

- Pipeline:
  - pending sample, failures for 9 minutes: status `validating`, no incident, no notification
    job, still enabled and `pending`;
  - next failure at 10 minutes or later: check disabled, `unavailable`, no `check_jobs` row,
    clocks NULL, one `check.sample_unavailable` event with the result's error, no incident;
  - pending sample, one failure then a success: `ok`, status `up`, still enabled;
  - `ok` sample failing: incident after 120 s (control);
  - ordinary check failing: incident after 120 s (control);
  - a `warning` result confirms a pending sample;
  - a result arriving for an `unavailable` sample changes neither status nor incidents;
  - the snapshot case: the in-memory check says `pending`, the live row says NULL (kept by the
    user meanwhile): the incident opens.
- Degraded evaluation: a pending sample with 10 failures out of 10 gets no degraded incident;
  the same probes on an ordinary check do.
- `PauseUnavailableSample` on SQLite and PostgreSQL: pauses a pending enabled sample and
  deletes its jobs; returns false and writes nothing for `ok`, NULL, already disabled or
  deleted rows; two concurrent calls pause once.
- Checks service: config change clears the marker, identical config keeps it, `sample: false`
  clears it (single and bulk), `sample: true` is a 400, enabling an `unavailable` sample makes
  it `pending` with jobs, clone and export carry no marker, the `sample` filter and the
  `samples` stat count what they should.
- Org availability, on both engines: nine checks at 100 % and one pending sample with only
  failures read 100 %; the same failures on an ordinary check lower the figure (control); the
  figure stays 100 % after the sample is paused and after it is deleted; it drops once the
  sample is kept (`sample: false`).
- Startup job: normal mode seeds `pending`; test and demo modes seed NULL.
- Migration: applies on both engines, and existing rows read NULL.

## Acceptance Criteria

- [ ] `checks.sample_state` exists on both engines, NULL on every existing row after the
      upgrade, `pending` on the checks a normal-mode first boot seeds.
- [ ] A pending sample that only fails opens no check incident and no degraded incident, and
      nobody is notified.
- [ ] Ten minutes after its first failure, at its next failing result, it is disabled, marked
      `unavailable`, has no job left, and one `check.sample_unavailable` event carries the
      error.
- [ ] One successful run makes a pending sample `ok`, after which it behaves like any check.
- [ ] The dashboard's org-wide availability ignores the results of `pending` and `unavailable`
      samples, and costs no extra query on `results` for an org without one.
- [ ] The visible status never reads `down` for a pending sample.
- [ ] Editing a sample's config, or `PATCH sample: false`, makes it an ordinary check;
      enabling an `unavailable` one makes it `pending` again.
- [ ] The check response carries `sample` and `sampleState`, the list accepts `?sample=`, the
      stats carry `samples`, and the OpenAPI document says so.
- [ ] Test and demo run modes are unchanged.
- [ ] `make lint` and `make test` pass; the new statements run on both engines
      (`make test-postgres` is left to CI).

## Open questions

1. **Pause the sample, or keep it running without ever opening an incident?** Recommended:
   pause. A paused check already reads correctly in every client (dashboard, API, badges, MCP),
   is not counted as down, and stops probing a target this network refuses. Trade-off: after
   fixing the network the user has to press "try again". Running it forever needs a way to
   show "failing but not an outage" in every place a status is rendered.
2. **Grace period: 10 minutes?** Recommended: yes. Shorter pauses a sample on a container
   whose network needs a few minutes at boot; longer leaves a `validating` row on the first
   dashboard for no benefit.
3. **Backfill the marker on existing installs?** Recommended: no (see section 1). Trade-off:
   on an install seeded before this release, the samples get no label and no "remove the
   samples" button; their owner has had them for weeks and can delete them from the list.
4. **Does renaming a sample make it the user's?** Recommended: no, only a config change or
   "keep" does. A renamed sample still watches a target we chose.

## Resolved open questions

1. Pause the sample (do not keep it running without incidents). (autopilot: recommended answer)
2. Use a 10-minute grace period. (autopilot: recommended answer)
3. Do not backfill the marker on existing installs. (autopilot: recommended answer)
4. Renaming a sample does not make it the user's; only a config change or "keep" does. (autopilot: recommended answer)

## Closing the issue

This spec does not close #1513 on its own. The implementing PR delivers the three
`pr: sample-checks` specs and its body **must** carry one `Closes #1513` line.
