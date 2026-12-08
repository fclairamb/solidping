# Daily scheduling review: spread colliding checks, assess check-worker sizing

## Context

Florent (2026-12-08): one daily job that does two things:

1. detect check jobs that run at the same moment and move them slightly, to
   spread the load;
2. tell whether the current host is correctly sized: should check workers be
   added or removed.

### What already exists

- **Phase.** A check's run times are phase-locked (spec `2026-07-05-08`,
  `server/internal/checkworker/scheduling/phase.go`):
  `phase = fnv64a(check.uid) mod period + regionIndex × spread`, in whole
  seconds. The phase is a pure function of the check UID. It never drifts, but
  it also cannot be moved: there is no stored offset to change.
- **Collisions are random, not rare.** Because the phase is a hash, the number
  of checks firing in a given second is roughly Poisson. Simulated with the
  real hash and random UUIDs, period 60 s, 20 trials each:

  | checks | mean per second | worst second (avg) | peak / mean |
  |---:|---:|---:|---:|
  | 100 | 1.7 | 5.0 | 3.0× |
  | 1 000 | 16.7 | 26.2 | 1.6× |
  | 5 000 | 83.3 | 105.6 | 1.3× |

  Checks of different periods (60 s and 300 s, say) also line up every few
  minutes. A peak second costs runner slots: claimed-but-not-due jobs park a
  runner (`solidping_check_runner_parked`), and a burst wider than the free
  runners turns into scheduling delay.
- **Per-job telemetry** on `check_jobs`: `cost_ewma_ms` (execution time),
  `delay_ewma_ms` (start lateness vs `scheduled_at`), `lane`. Aggregated on
  demand by `server/internal/scheduling/costdist`.
- **Per-worker Prometheus gauges**: `solidping_worker_free_runners`,
  `solidping_check_runner_parked`, `solidping_worker_busy_slow`,
  `solidping_check_scheduling_delay_seconds`.
- **Pool size** is `server.check_worker.nb` (`SP_SERVER_CHECK_WORKER_NB`,
  default 25), fixed at start. It is **not** reported to the database: the
  `workers` row has region, capabilities and version, not the pool size. So no
  server-side job can know a region's capacity today.
- **Daily jobs** already self-reschedule every 24 h (`jobs_cleanup`,
  `events_cleanup`), seeded by `job_startup.go`.

## Proposal

One new job type, `scheduling_review`, seeded at startup and rescheduled every
24 h, like `jobs_cleanup`. It runs once per deployment (the jobs table already
guarantees one runner). It works **per region**, because the workers of a
region share that region's load. Region-less jobs and each region are reviewed
separately.

### Part 1: spread colliding checks

**Load profile.** For each region, build a per-second occupancy profile over a
one-hour window (3 600 buckets). Each check job adds, at each of its fire
seconds in the window, `max(1, cost_ewma_ms / 1000)` runner-seconds spread over
the seconds it runs. The weight is the cost, not the count, so ten 50 ms pings
in one second matter less than two 8 s browser checks. Periods that do not
divide 3 600 are folded in approximately; that is good enough for a daily
estimate.

**Score.** `peak / mean` of the profile, and the list of seconds above
`target = mean × 1.5` (configurable).

**Stored offset.** New nullable column `checks.phase_offset_seconds` (folded
into `[0, period)` when read), plus `checks.phase_offset_moved_at` for the
cooldown. When set, `NextAlignedOffset` uses it in place of
`JitterFor(check.uid)` (`scheduling.PhaseJitter`). When null, the
current hash phase stays. Region spread keeps applying on top, so the regions of
a check move together and stay evenly staggered. Every phase computation
(reconcile, create, worker release, passive evaluator) goes through the one
helper, so they keep agreeing.

**Moves.** Greedy and bounded:

1. Take the most loaded second above target.
2. Among the checks firing in it, pick the cheapest one to move (lowest cost,
   then the one moved longest ago).
3. Move it to the least loaded second within a small window around its current
   phase: `±min(10 % of period, 30 s)`. Never further: a user who set a 5 min
   period should still see runs at about the same time of the minute.
4. Recompute and repeat, until no second is above target, or the daily budget
   is spent: at most 2 % of a region's checks moved per run (configurable).

Hysteresis: a move is kept only if the check's new seconds end up strictly
below what the crowded second carried, only seconds above the threshold (and
above 2 runner-seconds) are worked on, and a check moved in the last 7 days is
not moved again. As a last guard the plan is dropped if the total excess load
did not go down. The layout converges and then stays still, instead of
reshuffling every night. (A first draft also required a 5 % gain on the whole
excess per run; with a 2 % move budget that blocked every plan on a heavily
crowded region, exactly when it is needed, so it was dropped.)

**Applying a move.** Write `phase_offset_seconds`, then recompute the job's next
`scheduled_at` with `NextAligned`. One interval is shorter or longer by at most
the window, once. A run is never skipped: if the new phase would push the next
run more than `period + window` away, the job keeps its current `scheduled_at`
for that cycle and the new phase starts from the run after.

**Excluded:** heartbeat / push checks (they are not scheduled by us), passive
checks, checks with a period under 10 s, paused checks, and crawl (bulk lane) checks. The
offset is not exposed in the API: only the review writes it.

**New checks.** Worth doing in the same change: at creation, pick the least
loaded second of the region's profile (cached by the daily job) instead of the
hash phase. New checks then land in the gaps and the daily job mostly has
nothing to do. **Deferred to a follow-up:** it needs the region
profiles cached between runs; the daily review already fixes a crowded new
check within a day.

### Part 2: check-worker sizing

**Make capacity visible.** In-process workers report their pool size
(`server.check_worker.nb` after defaulting), `fast_lane_reserved` and a
`max_pool_hint` when they register: three new nullable columns on `workers`
(`pool_size`, `fast_lane_reserved`, `max_pool_hint`), kept when a later
registration does not report them. Null means unknown (a worker or agent that predates the
field), and a region with any unknown worker gets an "unknown capacity" verdict,
never a wrong one.

**Measures, per region, from data already in the database:**

- `capacity` = sum of the pool sizes of workers active in the last 10 min.
- `avg_busy` = sum over jobs of `cost_ewma_ms / period`: the average number of
  runners busy (Little's law).
- `peak_busy` = the peak of the Part 1 profile, after spreading.
- `delay_p95` = p95 of `delay_ewma_ms` over the region's jobs.
- `slow_share` = share of capacity the slow lane needs at peak.

**Verdict:**

- **Add workers** when `peak_busy > 0.7 × (capacity − fast_lane_reserved)`, or
  `delay_p95 > 2 s`. Recommended pool total:
  `ceil(peak_busy / 0.7) + fast_lane_reserved`.
- **Remove workers** when `peak_busy < 0.2 × capacity`, `delay_p95 < 500 ms`,
  and the region has more than one worker. Never recommend going below one
  worker per region, or below the pool needed with one worker lost (N+1).
- **OK** otherwise.

A spread that worked lowers `peak_busy`, so Part 1 runs first and Part 2 sizes
against the spread profile. That is the reason the two are one job.

**Host limit.** The job runs in one process and cannot see each worker's host.
Each worker already knows its memory limit (`internal/memlimit`). It reports a
`max_pool_hint` (memory limit / a per-runner estimate, higher when the worker
has browser checks), so the verdict can say "raise `SP_SERVER_CHECK_WORKER_NB`
to 40" when the host has room, or "add a worker" when it does not.

### Report, do not auto-adjust

The job **applies Part 1** (bounded, reversible: clearing `phase_offset_seconds`
restores the hash phase) and **only reports Part 2**:

- a log line for the spread and one per region;
- `GET /api/mgmt/scheduling/review` (super-admin), next to the
  cost-distribution endpoint: the review run on demand as a dry run, so it
  always shows the current state;
- Prometheus gauges: `solidping_region_check_capacity`,
  `solidping_region_check_peak_busy`, `solidping_region_check_load_peak_ratio`,
  `solidping_region_sizing_verdict` (-1 remove, 0 ok, 1 add), so a Kubernetes
  HPA or an alert can act on it;
- in SaaS mode, an ops notice (`internal/opsnotify`) when the verdict changes:
  **deferred to a follow-up**. A new notice needs a subscribable event, its
  copy in every dashboard locale and the dashboard checkbox; the gauge already
  lets an alert fire on `solidping_region_sizing_verdict == 1`.

Changing the pool size or the replica count stays the operator's: the pool size
is read at start, replicas belong to the orchestrator, and a wrong automatic
scale-down hides checks behind delay. An in-process auto-tune of the pool can
come later, once the verdicts have been right for a while.

Part 1 ships behind `server.scheduling.review_apply_spread`
(`SP_SCHEDULING_REVIEW_APPLY_SPREAD`, default `true`); the threshold and the
budget are `SP_SCHEDULING_REVIEW_PEAK_RATIO` (1.5) and
`SP_SCHEDULING_REVIEW_MAX_MOVES_PERCENT` (2).
With it off, the job computes and reports the moves it would make, without
writing them: a dry run to check the numbers on a real deployment first.

## Decisions

- One job, two parts, Part 1 before Part 2.
- Per region.
- Move by a stored `checks.phase_offset_seconds`, not by rewriting `scheduled_at` only
  (the phase would snap back at the next run).
- Window `±min(10 % of period, 30 s)`, budget 2 % of checks per region per day,
  7-day cooldown per check.
- Sizing is reported, never applied.

## Out of scope

- Moving deported agents' checks (an agent's own pool is the operator's host,
  not ours). They are counted in their region's profile but not resized.
- Cross-region rebalancing (moving a check to another region).
- Sub-second phases.

## Tests

- Table tests for the profile builder (mixed periods, costs, regions).
- Greedy mover: converges, respects window, budget, cooldown, exclusions, and
  never skips a run.
- `NextAligned` with and without `phase_offset_seconds`, every caller agreeing (reuse
  the phase tests of spec `2026-07-05-08`).
- Sizing verdict table: add / remove / ok / unknown capacity / N+1 floor.
- SQLite and Postgres for the new columns.
