---
sidebar_position: 11
title: Resource usage
---

# Resource usage

How much memory SolidPing needs, measured on the released image. The numbers below come from the benchmark tool shipped in the repository, so you can rerun them on your own hardware.

## Summary

With 100 HTTP checks running every 10 seconds, the SolidPing container holds about **45 MiB** of memory that the kernel cannot reclaim, and about **67 MiB** when the pages of the binary mapped in memory are counted. An idle instance uses the same amount, within 1 MiB.

Startup costs more than steady state. The highest usage the container recorded since boot was between 205 and 250 MiB, page cache included, and the process settles to the figures above within the 5 minutes of warm-up. Plan for the peak, not only for the steady state.

## Measurements

Version 0.64.0, image `ghcr.io/fclairamb/solidping:0.64.0`, measured on 2026-12-04.

| Scenario | Unreclaimable memory, median (max) | Proportional set size, median | Peak container usage, median (max) |
|---|---:|---:|---:|
| Idle, no check | 43.9 MiB (45.0) | 65.4 MiB | 205.1 MiB (209.8) |
| 100 HTTP checks every 10 s | 44.7 MiB (46.2) | 67.4 MiB | 214.0 MiB (227.4) |
| 1,000 HTTP checks every 10 s | 44.0 MiB (44.9) | 66.8 MiB | 233.6 MiB (250.5) |

What the columns mean:

- **Unreclaimable memory** is the anonymous and kernel memory charged to the container (cgroup v2). This is what counts against a memory limit and what the OOM killer looks at.
- **Proportional set size** adds the file-backed pages of the binary that are currently mapped. It is the closest figure to what `docker stats` or `top` shows for a settled instance.
- **Peak container usage** is the highest value the cgroup recorded since boot (`memory.peak`). It includes the startup heap and the page cache, which the kernel reclaims under pressure.

The difference between runs of the same scenario was at most 1.3 MiB on the unreclaimable figure, so the three scenarios are not distinguishable from each other on that column.

## How it was measured

- One container holding every role (API, check workers, job scheduler) with the built-in SQLite database. The figures are for the whole install; with PostgreSQL, the database's own memory comes on top.
- Container limits: 1 CPU and 1 GiB of memory, on a linux/arm64 Docker host.
- Each scenario was run 3 times from a fresh container: 5 minutes of warm-up, then one sample every 5 seconds for 5 minutes.
- The checks are HTTP checks against the instance's own health endpoint. A period of 10 seconds is shorter than what most installs use (60 seconds is common), so this is a heavier load than usual.
- For the 100-check scenario, the results were read back during a run: each of the 100 checks produced a result in every 12-second window, all with the status `up`. The same verification was not done for 1,000 checks on a single CPU, so read that row as memory with 1,000 checks configured.

## Running with a small memory limit

The 100-check scenario was also run once with the container limited to 128 MiB (`--memory=128m`). It ran for the 5 minutes of the test without being killed, with 43.0 MiB of unreclaimable memory at the median. This is a single run, enough to say that it works, not enough to recommend it as a setting.

## What is not covered

- **Browser checks.** They need a headless Chrome, which uses far more memory than SolidPing itself and runs outside this image.
- **PostgreSQL.** Its memory depends on its own configuration.
- **Long retention and large organizations.** The runs last 10 minutes and start from an empty database.
- **Other architectures.** The runs were made on arm64.

## Reproduce it

From a clone of the repository, with Go and Docker installed:

```bash
cd server && go build -o ../bin/membench ./cmd/membench && cd ..
./bin/membench -mode docker \
  -image ghcr.io/fclairamb/solidping:0.64.0 \
  -scenarios idle-all-sqlite,checks-100,checks-1000 \
  -label my-run
```

The report is written to `bench-results/` as Markdown and JSON. `wiki/runbooks/memory-profiling.md` in the repository describes every metric and the other scenarios.
