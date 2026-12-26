# Benchmark: SolidPing and Uptime Kuma

How we compare the resource usage of SolidPing and [Uptime Kuma](../uptime-kuma.md) without fooling
ourselves or the reader. The tool is `server/cmd/comparebench`, run with `make bench-compare`.

- This page: the protocol, how to run it, what may be published.
- [results-2026-12-24.md](results-2026-12-24.md): the first run, the review of an earlier report, and
  what SolidPing can improve.
- [results-2026-12-26-macbook-pro.md](results-2026-12-26-macbook-pro.md): the default profile on a MacBook Pro, 0 and
  500 monitors.

## The question

> On the same machine, with the same monitors, what does each tool cost to run, and does it do the
> work it was asked to do?

A cost without the second half means nothing: a tool that skips probes or loses results is cheaper.

## Rules

1. **Same work.** Both tools probe the same HTTP server, at the same interval, with the same number of
   monitors. The server counts the requests it receives: neither tool is trusted on what it did.
2. **Each tool as shipped.** Official images, no tuning variable, each created through its own public
   interface with its own defaults (SolidPing: the import API; Uptime Kuma: the Socket.IO events its
   dashboard sends, with the defaults of its "Add New Monitor" page). A tuned configuration can be
   measured too, as a separate stack with its name.
3. **Same limits.** Every container gets the same CPU and memory limit, without swap. A stack costs the
   sum of its containers, database server included.
4. **One stack at a time**, from an empty database, in an order that changes with each repetition.
5. **At least three repetitions, five to publish.** A cell shows the median, the lowest and the highest. When
   the ranges of two stacks overlap, or the medians differ by less than 5%, the result is "no difference
   shown".
6. **The fixed cost apart.** The bench also runs with no monitor. The difference, divided by the number
   of probes, is what one probe costs. A single monitor count mixes the two and does not extrapolate.
7. **Everything is published**: the measures SolidPing loses, the image digests, the
   machine, the command. The method is fixed before the run, and a run is not repeated because its result
   displeases.
8. **Differences in guarantees are stated next to the numbers** (see [What differs](#what-differs-between-the-two-tools)).

## What is measured

| Measure | Source | Why this one |
|---|---|---|
| CPU | The kernel's counter of each container, last sample minus first | Exact over the window. Averaging `docker stats` percentages is not. |
| Memory | Anonymous memory (`anon`, or `total_rss` on cgroup v1), median over the window | What the OOM killer cannot reclaim. The usage shown by `docker stats` includes file cache, which grows with the free memory. It is in the JSON as `workingSetMiB`. |
| Probes received / expected | The target | A tool that falls behind shows here |
| Interval error | The target: gap between two probes of a monitor, compared with the interval | A schedule that drifts or jumps shows here |
| Busiest second | The target | Bursts cost nothing on average, and hurt a small machine |
| Results stored / probes | The tool's own database after a graceful stop, compared with the target | Lost results show here |
| Connections per probe | The target | Tells whether connections are reused, which changes the CPU a lot |
| Database size | After the run: the SQLite files, or the size the server reports for the database | Only the order of magnitude: both tools roll old results up later |
| Disk writes | The kernel's counter, when the host reports it | Absent is written as absent, never as zero |

## Running it

```bash
make bench-compare                                   # defaults: 0 and 500 monitors, 5 repetitions, about 6 h
make bench-compare BENCH_COMPARE_ARGS="-monitors 0,100,500,2000"

# Is my change worth it? Two builds of SolidPing under the same protocol.
make bench-compare BENCH_COMPARE_ARGS="-interval 20s -warmup 1m -window 2m -reps 5 -monitors 500 \
  -stacks solidping-sqlite@acme/solidping:base,solidping-sqlite@acme/solidping:candidate"

# Where does the database time go? Not comparable with other runs: the database is instrumented.
make bench-compare BENCH_COMPARE_ARGS="-diagnose -stacks solidping-postgres -reps 1"

go run ./cmd/comparebench -h                         # from server/: every option
```

It needs Docker and writes `bench-results/<label>.json` and `.md` after each run. `-render a.json,b.json`
merges several benches into one set of tables.

It uses the engine of the current docker context (or `DOCKER_HOST`), and stops before the warm-up when that engine
does not report the anonymous memory or ignores `-cpuset`. On macOS, OrbStack passes; Kiri 0.2.1 does neither.
There, the containers run in a Linux VM: `-cpuset` pins its virtual CPUs, and macOS still picks the performance or
efficiency cores behind them. Say so next to the numbers.

Defaults and their reasons:

- **Interval 60 s**: the default of both tools. The window must be a whole number of intervals, otherwise
  the number of probes in it depends on the phase of each tool.
- **Warm-up 5 min**: SolidPing's heap holds its startup garbage for minutes
  ([memory-profiling.md](../../runbooks/memory-profiling.md), section 5). A shorter warm-up is fine for CPU, not
  for memory.
- **Window 10 min**: long enough to include the periodic jobs of both tools.
- **Target latency 20 ms**: a probe that answers instantly keeps no connection open. The target is on the
  same machine, outside the containers that are measured.

### Before publishing a number

- [ ] A machine that does nothing else, not a shared VM: `loadAverage` in the JSON is near zero at each start.
- [ ] No noisy run. A run whose `peakLoad` is above a quarter of the machine's cores is measured again, whatever its
      figures, and stays in the raw data. (Rule of 2026-12-26, for the runs after that date.)
- [ ] Pin the containers (`-cpuset 0,1`) and leave other cores to the target and to Docker.
- [ ] The default profile, 5 repetitions, at 0, 100, 500 and 2000 monitors.
- [ ] Current stable releases of both tools, pinned by tag (`-solidping-image`, `-kuma-image`), not `latest`.
- [ ] Both architectures when the text does not name one.
- [ ] Probes received and results stored between 99% and 101% for every stack. If not, the cost of that stack is not
      comparable and the text says so.
- [ ] The text gives the versions, the machine, the losses, "What differs", and links the raw JSON.
- [ ] The raw JSON is published with that text, never committed here: this repository keeps the results pages only.
- [ ] The docs site never carries the comparison. It goes on the marketing site, with this page as its method.

## What differs between the two tools

A reader must know these before reading a ratio.

| | SolidPing | Uptime Kuma |
|---|---|---|
| SQLite durability | `synchronous=FULL` (SQLite's default): a result survives a power cut | `synchronous=NORMAL`: the last results can be lost, the file stays valid |
| Database server | PostgreSQL | MariaDB. No engine is common to both, besides SQLite |
| Stored per probe | One result row (region, metrics, output) and updates of the check, its job and its region state | One heartbeat row, and updates of the minute, hour and day statistics |
| Work queue | Checks are leased from the database, so several workers and regions can share them | Timers in one process: one instance only |
| Health check of the image | Starts the `solidping` binary every 30 s | Starts a small program every 60 s |
| First probe | Spread over the interval by a hash of the check | On creation: monitors created together stay in step |
| Confirmation of an outage | After 2 minutes by default | At once by default (0 retries) |

The queue is what lets SolidPing run several regions. It has a cost even with one node, and that cost is part
of the result: it is not removed, and not apologised for.

## What this protocol does not say

- **Outages.** Every target answers 200. Detection time and the cost of incidents need equal confirmation settings,
  which the defaults do not give. To add as its own scenario.
- **Scale.** Nothing here finds the highest number of monitors a tool can hold.
- **Other monitor types, open dashboards, notifications, months of history.**
- **Your machine.** Ratios travel better than absolute numbers, and neither travels well from one CPU
  architecture to another.
