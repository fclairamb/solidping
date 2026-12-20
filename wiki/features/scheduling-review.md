# Daily scheduling review

Spec: `specs/done/2026/12/2026-12-08-01-daily-check-spreading-and-worker-sizing.md`.
Code: `server/internal/scheduling/review`, job `scheduling_review`
(`server/internal/jobs/jobtypes/job_scheduling_review.go`).

Once a day (first run one hour after a fresh start, then every 24 h) the jobs
node:

1. **Spreads** checks. It builds a per-second load profile of each job region
   over one hour (a run weighs its execution time, at least one second, since a
   claimed run parks a runner until its second). Seconds above
   `SP_SCHEDULING_REVIEW_PEAK_RATIO` × the mean (and above 2 runner-seconds) are
   crowded. It moves the cheapest checks out of them by at most
   `min(10 % of the period, 30 s)`, at most `SP_SCHEDULING_REVIEW_MAX_MOVES_PERCENT`
   of the movable checks per run, never a check moved in the last 7 days. A move
   writes `checks.phase_offset_seconds`, which replaces the hash jitter in every
   phase computation (`scheduling.NextAlignedOffset`); the region spread still
   applies on top. Clearing the column restores the hash phase. Passive, crawl
   and sub-10 s checks never move. `SP_SCHEDULING_REVIEW_APPLY_SPREAD=false` is a
   dry run.
2. **Sizes** each region against the runner slots its live workers reported
   (`workers.pool_size`, `fast_lane_reserved`, `max_pool_hint`, written at
   registration by in-process workers only). Verdict `add` when the peak uses
   more than 70 % of the non-reserved runners or the p95 start delay is above
   2 s; `remove` when the peak is under 20 %, the delay under 500 ms, and the
   region would still fit with its largest worker gone; `unknown` when a worker
   (a deported agent) did not report its pool. An `ok` region whose pool is
   more than twice the recommended runners gets the advice code `lower_pool`
   (a page hint only, no banner: an idle runner costs next to nothing, and the
   default pool of 25 would flag most small installs). Nothing is changed: the verdict
   is logged and exported.

Where to look:

- Dashboard, Server > Capacity (super-admin): the review run now as a dry run,
  per region: verdict and advice, workers and runners, average and peak busy
  runners against the 70 % target, p95 start delay, the load over the hour and
  the busiest seconds.
- A banner on every org page for super admins when the last daily review said
  `add` or `remove` for a region (`GET /api/mgmt/scheduling/review/last`).
  Dismissing it hides it until the next daily review.
- `GET /api/mgmt/scheduling/review` (super-admin): the review run now as a dry run.
- Logs: `Scheduling review: spread` and one `Scheduling review: region` line per region.
- Gauges: `solidping_region_check_capacity`, `solidping_region_check_peak_busy`,
  `solidping_region_check_load_peak_ratio`, `solidping_region_sizing_verdict`
  (-1 remove, 0 ok, 1 add, NaN unknown). Alert on `== 1`.

Not done yet: an operator notice (email, Slack) when the verdict changes, and placing new
checks in the quiet seconds at creation.
