# CI E2E Tests

## Overview

End-to-end tests run in CI as the `e2e-tests` GitHub Actions job, using Playwright
against the built solidping binary. The dash0 suite is split into **3 shards** that
run in parallel, each on its own runner. Each shard runs 2 Playwright workers, and
each worker has its own server and database.

## Architecture

```
build job (produces solidping binary)
    └── e2e-tests (matrix: shards 1, 2 and 3), each:
            1. Download binary artifact
            2. Start Postgres + 2 solidping servers (:4000, :4010), each on its own fresh DB
            3. playwright test --shard=N/3 (chromium, 2 workers, one per server)
            4. shard 1 only: status0 suite
               shard 2 only: session-continuity against a short-expiry side-car
            5. Upload blob report + failure artifacts
    └── e2e-report
            merge-reports → HTML report + results.json, slowest files in the step summary
```

The `ci` gate depends on `e2e-tests` (every shard). `e2e-report` is reporting only.

## Why 3 shards, 2 workers each, one server per worker

- **Nothing is shared between workers**: every spec shares the seeded `test` org,
  and several mutate it (integrations, system parameters, status-page domains), so
  two workers against ONE server would interfere. Each worker therefore gets its
  own server and database: `E2E_BASE_URLS` lists the servers and
  `web/dash0/e2e/base-url.ts` maps a worker's `TEST_PARALLEL_INDEX` to one of them
  (`baseURL`, `API_BASE` and the global-setup health wait all go through it).
- **3 shards, because that is where the E2E jobs stop being the slowest part of a
  run**: they then finish with the Postgres test layer (~18 min). A fourth shard
  shortens nothing until that job is split too. It was 2 until 2026-12-16
  (shard 1 took 21 min). Each runner has 4 vCPUs, which comfortably hosts
  2 servers + 2 browsers + Postgres.
- A spec that passes alone but fails here usually depended on state an earlier
  spec left behind in the same database: fix the spec, it is order-dependent.

### Balancing

Playwright splits by test **count** into contiguous parts (alphabetical file order),
not by duration, and the files at the start of the alphabet hold the slow tests
(1.9 s a test in the first third, 0.9 s in the last, on 2026-12-16). status0
(~1.8 min) runs on shard 1 and the session-continuity + SSO side-car (~1.2 min) on
shard 2. `PWTEST_SHARD_WEIGHTS: "24:29:47"` (read by Playwright 1.61, undocumented)
is the count split that evens the three jobs out. Recompute it from the merged
`results.json` when the shards drift apart: sort the tests by file, then pick the
counts that give each shard the same total duration, extra suite included. Re-check
the split when a shard starts finishing much later than the others.

## CI Environment

- **Runner**: ubuntu-26.04
- **Browser**: Chromium only
- **Database**: Postgres from `docker-compose.dev.yml` (`SP_DB_TYPE=postgres`), reset at start
- **Server env**: `SP_RUNMODE=test`, rate limiting off, `SP_AUTH_REGISTRATION_EMAIL_PATTERN=.*`, `SP_AUTH_AUTO_PERSONAL_ORG=true`
  (a local side-car must match these, see [local-e2e.md](local-e2e.md))
- **Test credentials**: `test@test.com` / `test` / org `test`

## Playwright Configuration (`web/dash0/playwright.config.ts`)

CI-specific behavior:
- `forbidOnly: true`
- `retries: 2`
- `workers`: one per entry of `E2E_BASE_URLS` (1 without it)
- Trace and video on the first retry only; screenshot on failure
- On GitHub Actions (`GITHUB_ACTIONS`), reporters are `blob` + `list`. A local
  `CI=true` run keeps the HTML/JSON reporters.

## Artifacts

- `playwright-report`: the merged HTML report, with `results.json` (every test's
  duration) inside. 7 days.
- `e2e-artifacts-1` to `e2e-artifacts-3`: failure screenshots, traces, videos, the
  status0 report and the server logs of each shard. 7 days.
- `blob-report-1` to `blob-report-3`: raw shard reports, input of the merge. 1 day.

To open a merged report locally: download `playwright-report`, then
`bunx playwright show-report <dir>`.

## Concurrency

A new push to a pull request cancels that PR's in-flight CI run. Pushes to `main`
and tag builds are never cancelled.

## Running Locally

```bash
# Against production build (builds everything, starts services)
cd web/dash0 && bun run test:e2e

# One shard, the way CI runs it: one server (own DB) per worker
cd web/dash0 && CI=true E2E_BASE_URLS=http://localhost:4300/d/,http://localhost:4310/d/ \
  bunx playwright test --shard=1/3

# Against running dev server (no build, no service management)
cd web/dash0 && bun run test:e2e:dev
```
