# MacBook Pro: SolidPing 0.78.0 and Uptime Kuma 2.5.13 (2026-12-26)

Protocol: [README.md](README.md). First run, on another machine: [results-2026-12-24.md](results-2026-12-24.md).

Raw data: [the night's run](data/2026-12-26-macbook-m2pro.json) and
[the load of the Mac, minute by minute](data/2026-12-26-macbook-m2pro-machine-log.csv); the runs measured again
([SolidPing, SQLite](data/2026-12-26-macbook-m2pro-rerun-solidping-sqlite-500.json),
[Uptime Kuma, SQLite](data/2026-12-26-macbook-m2pro-rerun-uptime-kuma-sqlite-500.json),
[SolidPing, PostgreSQL](data/2026-12-26-macbook-m2pro-rerun-solidping-postgres-0.json)) and
[their load](data/2026-12-26-macbook-m2pro-machine-log-rerun.csv).

> **CPU figures not publishable.** The profile is the protocol's (5 repetitions, 5 min of warm-up, 10 min measured), but
> the Mac was doing other work, a lot of it for about four hours. 100 and 2000 monitors were not measured.

## In short

- **Memory: SolidPing wins clearly, again.** 48 MiB against 133 with SQLite, 80 against 270 with a database server, for
  500 monitors every minute. The ranges are far apart, noise included.
- **CPU: SolidPing probably uses more on this machine.** With all five repetitions the ranges overlap, so the rule says "no
  difference shown". But two repetitions were drowned in noise, and in the three quiet ones SolidPing used 21% more with
  SQLite and 57% more with a database server, ranges apart ([below](#the-three-quiet-repetitions)).
- 0.78.0 does not have the batched claim, which cut SolidPing's CPU by 16% (SQLite) and 32% (PostgreSQL) on the first
  machine. The comparison has to be run again once it is released.

## Results

Started 2026-12-25 18:58 UTC, ended 2026-12-26 05:07 UTC. Interval 1m0s, warm-up 5m0s, window 10m0s, 5 repetitions, target
latency 20ms. Each container: 2 CPU, 1g of memory, no swap, pinned to CPUs 0,1.

Host: Apple M2 Pro (6 performance and 4 efficiency cores, 32 GB), macOS 27.2.1. The containers run in OrbStack's Linux VM: arm64, 10 CPUs,
14.7 GB, Docker 29.8.2, cgroup v2. The pinning is to the VM's virtual CPUs: macOS picks the physical cores.

Cells are the median, then the lowest and highest repetition. Every run is in, noisy or not.

### Idle, no monitor

| Stack | CPU (millicores) | Memory, anonymous (MiB) |
|---|---:|---:|
| solidping-sqlite | 3.4 (3.2 to 4.2) | 34.3 (34.0 to 34.6) |
| uptime-kuma-sqlite | 2.1 (1.9 to 11.9) | 108.3 (106.6 to 110.9) |
| solidping-postgres | 7.0 (4.3 to 10.3) | 45.5 (44.3 to 49.0) |
| uptime-kuma-mariadb | 2.1 (2.0 to 5.0) | 231.6 (229.5 to 234.4) |

### 500 monitors

| Stack | CPU (millicores) | of which database | Memory, anonymous (MiB) | Database after the run (MiB) | Boot (s) |
|---|---:|---:|---:|---:|---:|
| solidping-sqlite | 40.4 (38.9 to 91.6) | 0.0 | 48.0 (47.9 to 48.8) | 8.8 (8.6 to 8.8) | 1.9 (1.7 to 4.1) |
| uptime-kuma-sqlite | 33.9 (32.5 to 107.1) | 0.0 | 132.9 (131.6 to 136.5) | 1.8 (1.8 to 1.8) | 1.5 (1.4 to 2.2) |
| solidping-postgres | 59.3 (57.0 to 466.1) | 39.9 (38.4 to 300.8) | 79.7 (77.4 to 82.7) | 20.1 (20.1 to 21.1) | 1.4 (1.4 to 2.3) |
| uptime-kuma-mariadb | 41.1 (36.5 to 150.2) | 9.1 (7.5 to 25.6) | 270.0 (268.0 to 280.7) | 3.9 (3.9 to 4.0) | 3.0 (2.7 to 7.8) |

| Stack | Probes received / expected (%) | Results stored / probes (%) | Interval error p50 (ms) | p99 (ms) | Late by half an interval | Busiest second (probes) |
|---|---:|---:|---:|---:|---:|---:|
| solidping-sqlite | 99.8 (94.6 to 100.0) | 100.0 (99.9 to 100.0) | 42 (38 to 56) | 973 (972 to 21100) | 0 | 23 (19 to 126) |
| uptime-kuma-sqlite | 100.0 (99.8 to 103.5) | 100.0 | 5 (4 to 2212) | 72 (51 to 16494) | 0 | 156 (121 to 422) |
| solidping-postgres | 100.0 (90.0 to 100.1) | 100.0 | 41 (38 to 101) | 974 (971 to 96978) | 0 (0 to 504) | 23 (19 to 132) |
| uptime-kuma-mariadb | 100.0 (97.3 to 100.0) | 100.0 | 1 (1 to 265) | 36 (30 to 5558) | 0 | 109 (107 to 293) |

- CPU, solidping-sqlite and uptime-kuma-sqlite: no difference shown, the ranges overlap.
- CPU, solidping-postgres and uptime-kuma-mariadb: no difference shown, the ranges overlap.
- memory, solidping-sqlite and uptime-kuma-sqlite: solidping-sqlite uses 64% less.
- memory, solidping-postgres and uptime-kuma-mariadb: solidping-postgres uses 70% less.

### Cost of one probe

| Stack | 500 monitors (ms of CPU) |
|---|---:|
| solidping-sqlite | 4.45 (4.26 to 11.20) |
| uptime-kuma-sqlite | 3.82 (3.65 to 12.18) |
| solidping-postgres | 6.27 (6.00 to 61.18) |
| uptime-kuma-mariadb | 4.68 (4.13 to 18.27) |

## The noise

- **Load.** The Mac's 1-minute load was about 2.7 at rest, before the bench. From about 19:15 to 23:05 UTC, during
  repetitions 1 and 2, other containers on the Mac used several cores and the load reached 57.9. In repetitions 3 to 5,
  its average in each window was between 2.6 and 5.2.
- **Probes.** Five of the 20 runs with 500 monitors are outside the 99% to 101% that the protocol asks for: solidping-sqlite 98.8% and
  94.6%, solidping-postgres 90.0%, uptime-kuma-mariadb 97.3%, uptime-kuma-sqlite 103.5%. All are in repetitions 1 and 2. Both tools
  suffer from a starved machine, so this ranks neither.
- **CI jobs.** The Mac also hosts a CI runner. The rule set before the first result: a run whose window overlaps a CI job is measured
  again, whatever its figures. It applied to 4 runs. CI jobs overlapped all 4 new runs too, and they were not repeated:

| Run | First CPU | New CPU | First memory (MiB) | New memory (MiB) |
|---|---:|---:|---:|---:|
| solidping-sqlite, 500 monitors | 39.9 | 38.5 | 48.0 | 48.5 |
| solidping-sqlite, 500 monitors | 38.9 | 43.9 | 48.2 | 48.8 |
| uptime-kuma-sqlite, 500 monitors | 33.0 | 33.1 | 135.4 | 133.6 |
| solidping-postgres, no monitor | 4.4 | 4.2 | 48.6 | 45.6 |

The tables above hold the first runs, not the new ones: no median changes sides either way.

The rule missed the noise that mattered: it looked at CI jobs only, and the bad hours had none. It was not changed
after the fact. The next runs have a limit on the load itself
([checklist](README.md#before-publishing-a-number)), and the tool now records it (`peakLoad`).

### The three quiet repetitions

500 monitors, repetitions 3 to 5 only. We made this selection after seeing the results, on the load of the machine and not on
the figures, so it is an indication and not a verdict. It is here because the table with all five hides a loss.

| | SolidPing (millicores) | Uptime Kuma (millicores) | |
|---|---:|---:|---:|
| SQLite | 39.9 (38.9 to 40.4) | 33.0 (32.5 to 33.9) | SolidPing 21% more |
| Database server | 57.6 (57.0 to 59.3) | 36.8 (36.5 to 41.1) | SolidPing 57% more |

Two of the three SolidPing runs with SQLite and one of Uptime Kuma's overlapped a CI job, and are in the table of runs measured
again above. With the new runs instead, the order is the same.

## Two machines and an earlier report

500 monitors every 60 s, SolidPing against Uptime Kuma:

| Machine | CPU, SQLite | CPU, database server | Memory, SQLite (MiB) | Memory, database server (MiB) |
|---|---:|---:|---:|---:|
| Shared VM, x86_64 (2026-12-24) | 58.0 and 68.5 | 101.7 and 84.0 | 47 and 131 | 79 and 243 |
| MacBook Pro, arm64 (this run) | 40.4 and 33.9 | 59.3 and 41.1 | 48 and 133 | 80 and 270 |
| Laptop, x86_64 (earlier report, 0.77.0, one repetition) | 57 and 42 | 2.2 times more | about 3 times less | about 3 times less |

Memory barely moves from one machine to the next. For the CPU, SolidPing is ahead only on the shared VM, with SQLite.
