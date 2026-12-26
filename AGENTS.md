# AGENTS.md

Agent instructions for every coding agent (Claude Code, Codex, Cursor, Copilot, Gemini CLI). Each `CLAUDE.md` in the repo is a one-line `@AGENTS.md` stub so Claude Code loads the same file. Edit `AGENTS.md`, never the stub.

## Core technologies
- **Backend**: Go, exact version pinned in `server/go.mod` (see `server/AGENTS.md` for details)
- **Dashboard**: React + TanStack Router (see `web/dash0/AGENTS.md` for details)
- **Infrastructure**: Docker Compose with PostgreSQL for monitoring data storage
- **Monitoring**: Multi-protocol ping/health checking with distributed worker system
- **Docs site**: Docusaurus in `web/docs/` (baseUrl `/`).
  - All the documentation lives here, in `web/docs/`: a feature and its docs go in the same PR.
  - Published as a static site on `https://docs.solidping.io` (GitHub Pages, `.github/workflows/docs-deploy.yml`) on each release tag, and only then: a docs change on `main` reaches the site with the next release. It is not embedded in the binary.
  - The published docs describe the latest release, and self-hosted readers may run an older one. A page or section about a feature states the version that introduced it (`Since v0.70`). Never announce a version that is not released.
  - Images and videos live in `web/docs/static/`, compressed before the commit: an image at most 300 KB, a video at most 3 MB (`make lint-docs-media`, run by CI).
  - The server keeps the old addresses alive: `/docs/<page>` answers a 301 to `https://docs.solidping.io/<page>` (`server.docs_host` / `SP_DOCS_HOST`, `redirectToDocsSite`). Link `docs.solidping.io` in new text.
  - `docs.solidping.io/docs/<path>`, the address before the docs moved to the root, is kept by `web/docs/scripts/gen-old-docs-paths.ts` (redirect pages for HTML, copies for `.md`/`.txt`: GitHub Pages cannot answer a 301).
  - The API reference is generated at build from `server/internal/app/openapi/openapi.yaml`. The OpenAPI explorer is at `/openapi`.
  - `/changelog` is generated at build from the root `CHANGELOG.md` (entry conventions: `wiki/conventions/changelog.md`).
  - `llms.txt` / `llms-full.txt` come from `docusaurus-plugin-llms`, at the root of the docs site. The server's `/llms.txt` and `/llms-full.txt` redirect to them.
  - The marketing site (`www.solidping.io`) is the separate `solidping-website` repo. Internal engineering notes live in `wiki/`.
  - Never put competitor comparisons in the docs site. They go in `wiki/competitors/` (one `{name}.md` each, indexed in `wiki/README.md`).
  - The only competitor-facing pages in `web/docs/` are the `migrate-from-*.md` import guides.
  - Docs translations live in `web/docs/i18n/<locale>/` (hand-written pages only; API reference, changelog and internal stay English). Workflow, scripts and the `DOCS_LOCALES` build toggle: [`web/docs/i18n/README.md`](web/docs/i18n/README.md).

## Development workflow
Laptop only: if a server already runs on port 4000, apply code changes directly (`make dev` / `make dev-test` hot-reload). Never stop or `pkill` that devloop: run anything else on another port and kill it by PID. `rtk` prefixes, the k8xp VPN and `gopass` are user-global setup, not part of the repo. The maintainer's dev instance (`solidping.k8xp.com`) and the prod fleet are operated from the private `k8xp` repo (`k8s/solidping/OPERATIONS.md`). When a git answer gates a decision (current branch, did a merge land), check it with plain `git`: `rtk git` has reported stale and even invented branch names. Sandboxes and Claude cloud sessions: see [Without Docker](#without-docker-cloud-sessions-ci-like-sandboxes).

Before calling the API of any server, `GET /api/mgmt/version`: it gives the run mode (which credentials apply) and the commit actually serving.

1. Start infrastructure: `docker compose -f docker-compose.dev.yml up -d` (the root `docker-compose.yml` is the production example, never the devloop)
2. Run everything: `make dev` (backend + dash0 + status0 with hot reload)
2b. Local env: `make dev` sources `dev.priv.env` (git-ignored, shell `KEY=value` lines) when it exists, e.g. the `SP_AI_*` variables. A git worktree without one uses the main checkout's. Read secrets there with `$(gopass show -o <path>)`.
2c. Browser checks on macOS: `make dev` starts the `browser` compose container (`make dev-browser`) and points the server at it (`SP_CHECKERS_BROWSER_CDP_URL=ws://127.0.0.1:9322`). A local Chrome holds a "Capturing" assertion on each screenshot that keeps the display awake. That Chrome maps `localhost`/`127.0.0.1` to the Mac, so localhost targets work. `make dev BROWSER_CDP_URL=` uses a local Chrome again.
3. Test mode: `make dev-test` (same but with `SP_RUNMODE=test`)
4. Database changes: add migrations, then `make migrate`
4b. A migration file is never edited once a git tag contains it, whatever its name says (`027_v0_39_0` shipped in v0.38.1). Check with `git tag --contains $(git log --diff-filter=A --format=%h -1 -- <file>)`; if any tag lists it, add the next `NNN` instead. `make lint-migrations` and CI enforce it.

Dev logs live in `logs/*.log` (`backend.log`, `dash0.log`, `status0.log`), size-rotated with `.1`/`.2` suffixes (~20 MB cap); all three processes run as children of the `server/cmd/devloop` supervisor, so Ctrl-C stops everything.

### Without Docker (cloud sessions, CI-like sandboxes)
No Docker or Postgres is needed. SQLite is the default database. Full runbook: [wiki/runbooks/claude-cloud.md](wiki/runbooks/claude-cloud.md).

- Once per fresh sandbox: `scripts/cloud-setup.sh` (verifies Go, installs bun and golangci-lint into `~/.local/bin`, `make deps`, builds the frontend).
- Smoke-test server (run it in the background, then `curl localhost:4000/api/mgmt/version`): `cd server && SP_RUNMODE=test SP_DB_TYPE=sqlite SP_DB_DIR=$(mktemp -d) go run . serve`. Test-mode login is `test@test.com` / `test` / org `test`.
- Before pushing from a sandbox run `make lint` and `make test`. Leave `make test-postgres`, `make test-slow` and the full Playwright suite to CI.

### Key Makefile targets
| Target | Purpose |
|---|---|
| `make build` | Build everything |
| `make dev` | Hot-reload backend + dash0 + status0 |
| `make dev-test` | Same, with `SP_RUNMODE=test` |
| `make dev-saas` | Same, in SaaS mode — pairs with `../solidping-billing` `make dev` (see SaaS mode below) |
| `make test` | Run backend tests (`-short`: SQLite only, skips every Postgres suite) (`wiki/testing/test-layers.md`) |
| `make test-postgres` | Run the Postgres test layer (non-short, `-p 4`, `SP_TEST_REQUIRE_POSTGRES=1`) — exactly what the `backend-postgres` CI job runs, ~13 min |
| `make test-slow` | Run the `slowtests` build-tagged layer (live network + Docker); nightly in CI |
| `make test-upgrade` | Boot each released version (3 latest + previous minor, SQLite and Postgres), then HEAD on its database; needs docker (`wiki/testing/test-layers.md`) |
| `make test-dash` | Run dash0 Playwright tests |
| `make lint` | Lint backend + dash |
| `make fmt` | Format all code |
| `make migrate` | Run database migrations |
| `make bench-checks` | Benchmark check throughput (SQLite + Postgres) |
| `make bench-memory` | Measure memory precisely — fresh server per repetition, fixed sampling protocol, inter-run spread, `--compare` against a saved baseline. `BENCH_MEM_MODE=docker` (with `make bench-memory-image`) is the authoritative run; the default local mode is labelled non-authoritative in its own report. See `wiki/runbooks/memory-profiling.md` §5 |
| `make bench-compare` | Compare CPU, memory and schedule accuracy with Uptime Kuma, or two SolidPing builds with each other (`BENCH_COMPARE_ARGS`). Protocol and publication rules: `wiki/competitors/benchmark-uptime-kuma/` |

## Default credentials

| Mode | Email | Password | Org |
|---|---|---|---|
| Normal | `admin@solidping.io` | generated, printed once in the log (`First login` line); `SP_ADMIN_PASSWORD` pins it | `default` |
| Test or demo (`SP_RUNMODE=test`/`demo`) | `admin@solidping.io` | `solidpass` | `default` |
| Test (`SP_RUNMODE=test`) | `test@test.com` | `test` | `test` |

Rules:
- The seeded `admin@solidping.io` has `users.must_change_password`. This applies to every fresh database, including `make dev`.
- Its first login yields a session that reaches only `POST /auth/change-password`, `GET /auth/me` and `POST /auth/logout`. Everything else answers `403 PASSWORD_CHANGE_REQUIRED`, and dash0 lands on `/d/change-password`.
- Pick a new password, then use it in place of `solidpass` in every example.
- In the normal run mode the seed password is random and only appears in the first-boot log line (spec 2026-11-19-01). `make dev` and `make dev-backend` pin it to `solidpass` with `SP_ADMIN_PASSWORD`, and `make dev-test` runs in test mode, so all keep `solidpass`.
- The test-mode user `test@test.com` is not flagged (created in `server/test/testdata/testdata.go`). Playwright suites sign in with these fixed credentials.

## SaaS mode & entitlements

`SP_DEPLOYMENT_MODE=saas` switches per-org defaults to the SaaS tier; the billing service (`../solidping-billing`) writes entitlements through a **signed** `PUT /api/v1/orgs/:org/entitlements`. Never collapse `entitlements.billing_upgrade_token_secret` into `billing_inbound_secret` (security regression). Full wiring, key rotation and operator migration: [wiki/features/saas-mode.md](wiki/features/saas-mode.md) and [wiki/features/entitlements.md](wiki/features/entitlements.md).

## Frontend UI conventions

Design reference (live): `http://localhost:4000/d/orgs/default/design-reference`. Source: [`web/dash0/src/routes/orgs/$org/design-reference.tsx`](web/dash0/src/routes/orgs/$org/design-reference.tsx).

- Read it before any frontend change (new page, tweak, one-off component).
- It renders every shipped primitive with its import line. Reuse those, not raw Radix or custom code.
- If a needed primitive or pattern is missing, add it to the reference page in the same change.

Frontend rules:
- Every page must be usable on mobile: responsive layouts, no fixed widths, large touch targets.
- 401: redirect to login with `?returnTo={currentPath}`. 403: show "Permission Denied", never redirect (causes loops). See `wiki/conventions/frontend-errors.md`.
- Editing always navigates to a dedicated route (`/<resource>/new`, `/<resource>/$id`) — never in a modal dialog.
- Row actions: prefer two ghost icon buttons (`Pencil` / `Trash2`) over a `MoreVertical` menu.
- Every page runs under a Content-Security-Policy (spec 2026-09-25-28, `server/internal/securityheaders`, docs `web/docs/docs/configuration/security-headers.md`).
  - No `eval` / `new Function` anywhere (dash0 sets zod `jitless` for this).
  - No new inline `<script>` outside the SPA shell (shell scripts are hashed from the embedded build).
  - status0 may only fetch first-party (`img-src` / `font-src` / `connect-src 'self'`).
  - Add a new external origin dash0 needs to `dashboardPolicy()` with a comment saying why. Otherwise prod blocks it silently (`make dev` proxies to Vite, no CSP).
  - E2E `status-page-appearance.spec.ts` asserts zero violations.

## REST API conventions
- Wrap list responses in `{ "data": [...] }`, never return a bare array.
- Use `$uid` in URL paths (not `$id`).
- Use `PATCH` for updates, `q` for search, `limit` for page-size.
- camelCase for all JSON properties and query parameters.
- Multi-value query params use the singular form, comma-separated (e.g. `?checkUid=a,b`).
- Full endpoint list: `wiki/api-specification/`.
- Every route under `/api/` is declared in `server/internal/app/openapi/openapi.yaml`, in the same PR: the SDKs, the Terraform provider and the Ansible collection are checked against it. `TestOpenAPI_EveryAPIRouteIsDocumented` enforces it; `internal/app/testdata/openapi_undocumented_routes.txt` is the older debt and may only shrink.

### Error shape
```json
{ "title": "Human message", "code": "MACHINE_CODE", "detail": "More detail" }
```
Key codes: `INTERNAL_ERROR`, `VALIDATION_ERROR`, `NOT_FOUND`, `UNAUTHORIZED`, `FORBIDDEN`, `CONFLICT`. See `server/internal/handlers/base/` for the full list.

### Quick API test
```bash
TOKEN=$(curl -s -X POST -H 'Content-Type: application/json' \
  -d '{"org":"default","email":"admin@solidping.io","password":"solidpass"}' \
  'http://localhost:4000/api/v1/auth/login' | jq -r '.accessToken')
curl -s -H "Authorization: Bearer $TOKEN" 'http://localhost:4000/api/v1/orgs/default/checks'
```

## Observability toggles

`SP_PROMETHEUS_ENABLED` (default true), `SP_METRICS_SCRAPE_TOKEN` (unset means `/metrics` 404s), `SP_PROFILER_ENABLED` (default false), `SP_OTEL_ENABLED` (default false) are independent. `SP_OTEL_AUDIT_ENABLED` (default false) needs `SP_OTEL_ENABLED` but not `SP_OTEL_LOGS`. Details: [wiki/runbooks/observability-toggles.md](wiki/runbooks/observability-toggles.md).

## Testing
- **Backend**: table-driven tests + testcontainers for integration (see `server/AGENTS.md`)
- **Dash0**: Playwright E2E in `web/dash0/e2e/` (see `web/dash0/AGENTS.md`)
- Comprehensive coverage expected for new features
- To reproduce or verify UI behaviour, write or run a Playwright spec rather than driving a browser through an MCP tool (much slower). Use the user's browser only when the flow needs their logged-in session.
- Local E2E runs use a side-car server, never the `:4000` devloop. Recipe and traps: [wiki/testing/local-e2e.md](wiki/testing/local-e2e.md). A full suite run must stay under 1 hour; a slower run is a harness bug to fix, not to wait out.
- Flaky tests are bugs: root-cause them, never re-run to green ([wiki/testing/flaky-tests.md](wiki/testing/flaky-tests.md)). A test asserting an absence needs a positive control.
- Fix lint findings in code. Never relax `.golangci.yml` or the eslint config to get green. Local linter vs CI parity, red-CI traps and the release flow: [wiki/runbooks/ci-and-release-triage.md](wiki/runbooks/ci-and-release-triage.md).
- Server behaviours that mislead when operating a deployment (migrations on rollout, inert env vars, provider callbacks, check diagnosis): [wiki/runbooks/operations-gotchas.md](wiki/runbooks/operations-gotchas.md).

## Never name a real company — use `acme`

- Never write a real company name in this repository: specs, tests, fixtures, sample data, code comments, doc examples, commit messages, changelog, PR descriptions, wiki, issue reports.
- This covers every third party: employers, customers, vendors, organizations of bug reporters.
- Never identify a real SolidPing user or org either (name, email, org slug or name), e.g. when citing PostHog replays, logs or DB rows. Cite the first 8 characters of their UUID: user `1a2b3c4d` (org `5e6f7a8b`).
- Replace it with `acme`, keeping the shape of what you replace:

| Instead of | Use |
|---|---|
| a company name | `acme` |
| an org slug / handle | `acmetech`, `@acmetech/aws-paris` |
| a domain | `acme.com`, `status.acme.com` |
| an email | `alice@acme.com` |
| a person at a company | `alice` / `bob` (no surname, no employer) |

Why: the repository is public and a released tag cannot be recalled. Enforce the rule when writing, not in a later cleanup.

Exceptions:
- Names of technologies and services SolidPing integrates with (Slack, Telegram, OVH, Prometheus, Cloudflare...) are fine.
- Do not rewrite already-published history. If you find a real name in the tree, replace it and say so.

## Specs
- Filename format: `YYYY-MM-DD-NN-title.md` (`NN` unique per day across `specs/todos/` and `specs/done/YYYY/MM/`)
- Active: `specs/todos/`, Done: `specs/done/YYYY/MM/`, Backlog: `specs/backlog/`, Cancelled: `specs/cancelled/`
- Never delete the `specs/todos/` directory itself, even when it is empty.

## Before fixing an issue
Check that nobody already works on it: `gh pr list --state open --search "<issue number>"`, and the issue's labels. An `autopilot` label means autopilot owns it and opens its own PR (on 2026-12-14 a parallel session duplicated autopilot's #1469 as #1470). Push to that PR instead of opening another.

## Batch branches
`/implement-todos` integrates each spec on the branch of the PR that delivers it: the batch PR (`feat/todos-<date>`, a draft until all its specs are done), or the PR of a spec filed with `/todo --own` or `--group`.
- Never change the current branch of a checkout a batch is working in. The working tree is shared with subagents and concurrent automations: a `git checkout` can strand the batch branch or race their git operations.
- A step that needs another branch uses a separate `git worktree` (batch runs use `.claude/worktrees/todos`) instead of switching this tree's current branch.

## Agent instruction files

- Keep every `AGENTS.md` under 300 lines (hard limit 500) and 20 KB. Check: `make lint-agent-docs`.
- When a file grows, move reference material (schemas, cookbooks, long rationale) to `wiki/` and leave a one-line "read when" link. Keep only commands and rules here.
- Never run `git stash`, `git reset --hard` or `git clean` in a shared working tree (enforced for Claude by `.claude/settings.json`, applies to every agent).
- Migration rules: [wiki/conventions/migrations.md](wiki/conventions/migrations.md). Spec workflow: [wiki/conventions/specs-workflow.md](wiki/conventions/specs-workflow.md). Slash-command procedures: [wiki/conventions/agent-commands.md](wiki/conventions/agent-commands.md).
