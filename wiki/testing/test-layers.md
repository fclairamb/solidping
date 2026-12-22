# Go test layers — what runs where

`make test` does not test PostgreSQL. It never has. If you are here because you
are about to trust it, read the next two sections and stop.

## The short version

| Layer | Command | Runs on a PR? | What it covers |
|---|---|---|---|
| **Short** | `make test` (`go test ./... -short`) | No: the Postgres layer runs the same tests. Nightly, under the race detector | Everything that needs no database beyond SQLite. |
| **Postgres** | `make test-postgres` | Yes — `backend-postgres` job | Every `*_postgres_test.go` + every other `testing.Short()`-guarded suite. Embedded PostgreSQL, 3 shards by package (`scripts/go-test-shard.sh`). |
| **Upgrade** | `make test-upgrade` | When the change touches the database, the configuration, encryption, `main.go` or `go.mod`; always on the release PR | Boots a released image, then HEAD on the database it left. See below. |
| **Slow** | `make test-slow` (`-tags slowtests`) | **No** — nightly only | Live WHOIS/RDAP, a live TLS dial, and the Pebble ACME suite (Docker). |
| **E2E** | `cd web/dash0 && bun run test:e2e` | Yes — `e2e-tests` job | Playwright against a built binary + a Postgres service container. See [e2e-ci.md](e2e-ci.md). |

## Why the layers exist

`-short` used to guard three unrelated needs at once:

1. needs an embedded PostgreSQL,
2. needs the public internet (`checkdomain` looked up a real domain by WHOIS,
   `checkssl` dialed a real host),
3. needs a Docker daemon (`tlsedge`'s Pebble ACME end-to-end suite).

CI's only Go test invocation was `go test -count=1 ./... -short`, so **the only
database CI had ever exercised was SQLite** — while production runs Postgres.

That is not theoretical. Spec `2026-09-11-03` shipped the org-parameters API
with a key pattern allowing hyphens, against a Postgres `CHECK` constraint that
had refused hyphens since the released `001` baseline. SQLite's `parameters`
table carried no such CHECK, so all four of the feature's tests passed, three
independent audit rounds certified it clean, and the feature's own documented
flagship example — `PUT /api/v1/orgs/:org/parameters/sso-authtest-password` —
answered HTTP 500 in production. Two of the four tests written *specifically*
to catch that bug were `--- SKIP` in CI, and `go test` printed `ok`.

Because dropping `-short` would have switched all three needs on at once,
spec `2026-09-12-05` separated them: needs 2 and 3 moved behind a
`//go:build slowtests` tag, and everything merely Postgres-backed kept only its
`testing.Short()` guard — so it can now run on every PR without dragging
registrar flakiness or a container pull into the merge path.

## Running the Postgres layer locally

```bash
make test-postgres
```

which is exactly:

```bash
cd server && SP_TEST_REQUIRE_POSTGRES=1 go test -count=1 -p 4 -v ./...
```

Three parts, none of them optional:

- **no `-short`** — that is the whole point.
- **`-p 4`** — packages run concurrently (suites stay serial *within* a
  package). This was `-p 1` until 2026-10-11, because concurrent embedded
  instances killed each other in three ways, all fixed now:
  1. a shared runtime dir (`pwfile` included): each instance has its own;
  2. every test process's startup orphan sweep took a live instance for an
     orphan (embedded-postgres wipes the data dir, owner marker included,
     before initdb) and killed it: `internal/db/postgres/embeddedpg` rewrites
     the marker, gives markerless dirs a grace window, and its pgrep fallback
     only kills processes whose data dir is gone;
  3. 16 hand-numbered ports were claimed by two packages each:
     `TestFixedTestPortsAreUniqueAcrossPackages` (`internal/testsupport`)
     fails on any reuse.

  The layer went from ~40 min in CI at `-p 1` to ~13 min on a laptop at `-p 4`.
- **`SP_TEST_REQUIRE_POSTGRES=1`** — see below.

First run downloads a PostgreSQL distribution into `~/.embedded-postgres-go`;
after that it is cached (CI caches the same directory with `actions/cache`).

To run one package while iterating:

```bash
cd server && SP_TEST_REQUIRE_POSTGRES=1 go test -count=1 -v ./internal/handlers/orgparams/
```

## `SP_TEST_REQUIRE_POSTGRES` — why a skip must be a failure

Every Postgres-backed suite in the tree ends its startup guard the same way:

```go
svc, err := postgres.New(ctx, &postgres.Config{Embedded: true, Port: ...})
if err != nil {
    testsupport.PostgresUnavailable(t, err)  // was: t.Skipf(...)
}
```

Skipping is right on a laptop with no Postgres binaries downloaded. It is
exactly wrong in CI: a job whose entire purpose is to exercise Postgres would
report `ok` having proven nothing the moment the binary download is blocked, a
port clashes, or two packages race over the shared `pwfile`. A CI job built on
skip-on-failure does not catch the bug above — it *reproduces* it.

So `internal/testsupport` reads `SP_TEST_REQUIRE_POSTGRES`; when it is set,
`PostgresUnavailable` and `PostgresInitFailed` call `t.Fatalf` instead of
`t.Skipf`. CI sets it. Local runs leave it unset and keep skipping.

`TestMain` has no `*testing.T` and so cannot reach `t.Fatalf`; the variant for
that shape is `testsupport.PostgresUnavailableTestMain(os.Stderr, err)`, which
reports whether the caller must `os.Exit(1)` instead of running the suite empty.
`server/test/integration/scenario` is its one caller — it boots a shared
embedded Postgres for seven scenarios and used to run them all as skips when
that failed.

Never "fix" a red `backend-postgres` job by unsetting the variable. A red job
there means embedded Postgres could not start, and the next thing that fails
silently will be a real regression.

## Belt and braces: the CI guard step

`go test` prints `ok` for a package whose every test skipped, so exit status
alone is not evidence. Both `backend-postgres` (in `ci.yml`) and the nightly
Postgres job parse the `-v` output and fail if:

- any `--- SKIP` line names a Postgres test, or
- the log contains `testsupport`'s own skip wording (which can only appear if
  `SP_TEST_REQUIRE_POSTGRES` never reached the test binary — this one does not
  depend on how the test is named), or
- (in `backend-coverage`, over the three shards) fewer than **100** top-level `--- PASS` lines name one (116 such tests exist
  as of spec `2026-09-12-05`).

If you add or remove Postgres suites in bulk, that floor is the number to
revisit — raise it when the count grows; lower it only alongside a real
deletion, never to make a red job green.

## The upgrade layer

`scripts/upgrade-test.sh <sqlite|postgres> <from-tag>` runs one leg: the released
image `ghcr.io/fclairamb/solidping:<tag>` fills a database in test mode (30 s of
checks), HEAD starts on it, and the script asserts:

- health answers `ok` within 60 s, and the log has no "half-migrated" or "migration content changed";
- every HEAD migration is listed in `bun_migrations`;
- the counts of checks, incidents, status pages, integrations and members are unchanged;
- an enabled check gets a result newer than the old version's last one (the scheduler runs on upgraded data). The watched check must be enabled: every fixture check has a seeded `created` row, and a disabled one never gets another result;
- SQLite only: the `solidping.db.pre-<migration>.bak` exists when HEAD has a newer migration.

`scripts/upgrade-test.sh --matrix` prints the legs, one `<engine> <tag>` per line: the 3 most
recent `v*` tags plus the newest tag of the previous minor, each on both engines, minus
`SKIP_TAGS` (top of the script, starts with `v0.38.4`, whose 027 edit is covered by
`migration_028_split_027_test.go`). CI builds the legs from it (`upgrade-matrix` then `upgrade`
in `ci.yml`, both gating the `ci` job). Locally, `make test-upgrade` runs the whole matrix and
needs docker, jq and sqlite3. A single leg: `HEAD_BIN=./solidping scripts/upgrade-test.sh sqlite v0.38.6`.

A tag enters the matrix the moment it is pushed, about 20 minutes before its own CI publishes
its image. CI sets `IMAGE_WAIT=1500` so a leg retries the pull that long instead of failing on
"not found" (the job timeout is 35 minutes for that reason). The default is 0: locally a
missing image fails at once.

It complements `scripts/check-frozen-migrations.sh` (static) and does not replace it.

CI builds its own Go-only binary for the `upgrade` job (no frontends), so the layer also runs on
release-please PRs, where `build` is skipped. The `ci` gate only fails on `failure`/`cancelled`,
so a skipped upgrade job (wiki-only or docs-only change, tag push) still passes.

### Positive control: proving the layer can go red

Run on a throwaway branch, never committed. Each sabotage must turn a leg red on the named
assertion (`HEAD_BIN=./solidping scripts/upgrade-test.sh sqlite v0.38.6` is enough for one):

| Sabotage | How | Expected failure |
|---|---|---|
| (a) edit a released migration | change the SQL of `027_*.up.sql` in both engines' `migrations/` | the HEAD log contains "migration content changed", or the health timeout |
| (b) migration failing on seeded data | add `NNN_x.up.sql`: `ALTER TABLE status_pages ADD COLUMN x TEXT NOT NULL;` | "HEAD did not become healthy"; the `bun_migrations` tail printed before the failure must not list `NNN` |
| (c) HEAD loses data | at startup run `DELETE FROM status_pages` | "the counts changed across the upgrade" |

`SKIP_TAGS` check (no docker needed): `SKIP_TAGS="v0.38.4 v0.38.6" scripts/upgrade-test.sh --matrix`
must print the next tag (`v0.38.2`, then `v0.38.3`, `v0.38.5`, `v0.37.0`) in place of `v0.38.6`.

## The `slowtests` layer

Four suites, all excluded from `make test`, `make test-postgres` and every
per-PR job:

| File | Needs |
|---|---|
| `internal/checkers/checkdomain/checker_live_test.go` | Public internet (real WHOIS/RDAP) |
| `internal/checkers/checkssl/checker_live_test.go` | Public internet (real TLS dial) |
| `internal/tlsedge/acme_e2e_test.go` | Docker (Pebble ACME CA) |
| `internal/tlsedge/pebble_test.go` | Docker (plumbing for the above) |
| `internal/notifications/otlp_audit_live_test.go` | Docker (OpenTelemetry Collector receiving an audit batch over OTLP/HTTP) |
| `internal/notifications/syslog_audit_live_test.go` | Docker (syslog-ng receiving an audit batch as RFC 5424 over TCP, octet-counted) |

```bash
make test-slow
```

They run in `.github/workflows/nightly.yml` (03:17 UTC, plus
`workflow_dispatch`), which asserts all four PASS by name — a Docker-less runner
would otherwise skip them into invisibility.

`golangci-lint` is configured with `build-tags: [slowtests]`, so these files are
still linted on every PR even though they are not compiled into any PR test run.

The same workflow runs **Trivy** (job `trivy`), report-only: it scans the tree
(Go and bun dependencies), the Dockerfiles/Helm/compose config, and the
`nightly`, `latest`, `latest-chrome` and `sp:latest` images, then uploads the
HIGH/CRITICAL fixable findings to the Security tab (code scanning, one category
per target). It never fails the run. Accept a finding by adding its ID to
`.trivyignore.yaml` with the reason, scoped to its path.

Note: `internal/db/postgres/support_inbox_migration_postgres_test.go` mentions
`testcontainers` in a comment but does **not** use it — it is a pure text
assertion over a shipped `.sql` file, needs nothing, and deliberately stays in
the PR layer.

## Adding a test — which layer?

- **Needs no database, or SQLite only** → nothing to do; it runs everywhere.
- **Needs PostgreSQL** → guard with `testing.Short()` and route the startup
  failure through `testsupport.PostgresUnavailable` /
  `testsupport.PostgresInitFailed` (or `PostgresUnavailableTestMain` from a
  `TestMain`) — never a bare `t.Skipf`, whatever the wording. Claim a port number no other
  *package* uses (see the port-numbering note in
  `internal/db/postgres/postgres_headroom_postgres_test.go`);
  `TestFixedTestPortsAreUniqueAcrossPackages` fails the build otherwise. Prefer one shared
  instance per package via `sync.Once` + `TestMain` —
  `internal/handlers/orgparams/service_postgres_test.go` is the worked example,
  and explains what happens when you do not.
- **Needs the public internet or Docker** → put it in its own file with
  `//go:build slowtests`, and add it to the nightly workflow's by-name PASS
  assertion.

## Coverage target

The backend target is 90% of hand-written statements (the enforced floor is
87%; CI measured 83.5% on 2026-10-23 when the same local command reported 84.5%, and the local command reports 88.5% on 2026-10-25 (after the fake-server, fault-injection, CLI, job-sweep, MCP, partial-update and query-fault sweeps), while the badge from main's CI read 86.6% the day before, so measure
with the CI job's exact command before ratcheting, until the remaining gap closes), measured on the Postgres
layer and enforced by the `backend-coverage` job through `COVERAGE_MIN`
(ratchet rule: raise it to the last measured value, never lower it). Frontend
coverage (dash0, status0) is report-only, with no threshold. Details and the
baseline: [coverage.md](coverage.md).

## Known gap

The Postgres layer still costs ~13 minutes per PR (at `-p 4`, before the split in 3 shards) because embedded PostgreSQL boots
once per *suite function* rather than once per run — 83 `Embedded: true` call
sites each start their own instance. Rewiring those helpers to accept an
external DSN would let one Postgres serve every suite and cut that
substantially. Spec `2026-09-12-05` deliberately deferred it; it is a
worthwhile follow-up, not a blocker.
