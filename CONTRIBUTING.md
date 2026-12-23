# Contributing to SolidPing

The most useful contribution is an idea, a use case or a bug report. Open an
[issue](https://github.com/solidping/solidping/issues) or a
[discussion](https://github.com/solidping/solidping/discussions) and say what
you were trying to do and what got in the way.

## Ideas before code

Most of the code is written by the maintainer, from the issue. Reviewing a pull
request often takes longer than making the change, so:

- Open an issue or a discussion before writing any code, and wait for an answer.
- Expect that the change may be implemented from your issue rather than merged
  from your pull request.
- A pull request with no issue behind it may be closed without a review.

Larger work is tracked as a spec file in `specs/todos/` (see the naming
convention in [`AGENTS.md`](AGENTS.md#specs)). You don't need to write one, but
it explains why a PR may reference `specs/todos/YYYY-MM-DD-NN-*.md`.

The rest of this page is for the pull requests that do get opened. Deeper
conventions live in [`AGENTS.md`](AGENTS.md) (repo-wide) and the `AGENTS.md`
files under `server/` and `web/dash0/`.

## Local setup

Prerequisites: Go (version pinned in [`server/go.mod`](server/go.mod); CI runs
the version pinned in [`.github/workflows/ci.yml`](.github/workflows/ci.yml)),
[Bun](https://bun.sh) for `web/dash0` and `web/status0` (no npm/Node), and
Docker for PostgreSQL.

```bash
docker compose -f docker-compose.dev.yml up -d   # infrastructure (Postgres)
make dev                # backend + dash0 + status0, hot reload
make dev-test           # same, with SP_RUNMODE=test
```

Default credentials are in [`AGENTS.md`](AGENTS.md#default-credentials) — note
that the seeded admin (`admin@solidping.io`, password `solidpass` in test mode,
generated and logged once otherwise) is forced
through a password change on first login; the test-mode user
(`test@test.com` / `test`) is not.

Database changes: add a migration, then `make migrate` (see
[`wiki/conventions/database.md`](wiki/conventions/database.md) for the
one-migration-per-release convention before adding a new file).

## Tests are part of the change

Every pull request that adds functionality or fixes a bug must add or update
automated tests that cover it, in the same PR:

- Go: table-driven tests next to the code (`*_test.go`), run by `make test`
  (SQLite layer) and `make test-postgres` (Postgres layer, what CI runs).
- Dashboard: unit tests (`bun run test:unit`) and, for user-visible flows, a
  Playwright test under `web/dash0/e2e/`.

A bug fix comes with a test that fails without the fix. CI runs the whole
suite on every pull request (see [`ci.yml`](.github/workflows/ci.yml)) and a
pull request does not merge while it is red; backend coverage is gated so it
never goes down. The test layers are described in
[`wiki/testing/test-layers.md`](wiki/testing/test-layers.md).

## Before opening a PR

```bash
make fmt && make lint && make test
```

If you touched `web/dash0`, also run its own gates from
[`web/dash0/AGENTS.md`](web/dash0/AGENTS.md):

```bash
make build-dash0
cd web/dash0 && bun run lint && bun run test:unit
```

Playwright E2E for the dashboard lives under `web/dash0/e2e/`
(`bun run test:e2e`).

Add a description worth a changelog entry only if the change is user-visible
— release-please writes the changelog from the PR title and body per
[`wiki/conventions/changelog.md`](wiki/conventions/changelog.md).

## PR titles are conventional commits

This repo squash-merges exclusively with the **PR title as the commit
subject**, and release-please parses that subject to build the changelog and
pick the next version. A title it can't parse is silently dropped from both.

Format: `<type>[(scope)][!]: <description>`, allowed types
`feat|fix|perf|revert|docs|style|chore|refactor|test|build|ci` (enforced by
[`.github/workflows/pr-title.yml`](.github/workflows/pr-title.yml)). One PR
per topic.

## Never name a real company — use `acme`

No real company name (employer, customer, vendor) belongs anywhere in this
repository — not in fixtures, tests, sample data, comments, or commit/PR text.
Use `acme` (`acme.com`, `acmetech`, `alice@acme.com`) instead, keeping the
shape of what you're replacing. See [`AGENTS.md`](AGENTS.md#never-name-a-real-company--use-acme)
for the full rule and why.

## Translations

SolidPing speaks English, French, German, Spanish, Chinese, Russian, Polish, Japanese, Korean, Italian, Ukrainian and
Portuguese (Brazil and Portugal). To fix a wording or translate missing strings, use
[Crowdin](https://crowdin.com/project/solidping): sign in, pick a language,
edit or vote on any string in the web editor. No JSON, no pull request: a
daily job brings the translations back to this repository as one PR. To ask
for a new language, open an issue or start translating it on Crowdin; it
ships once the apps load it.

Editing the locale JSON files directly in a PR works too. Every key exists in
all thirteen languages (the parity tests fail otherwise), and the terms already
chosen per language are in
[`wiki/conventions/dash0-translations.md`](wiki/conventions/dash0-translations.md).
How the sync works: [`wiki/conventions/crowdin.md`](wiki/conventions/crowdin.md).

## Docs & wiki

[`web/docs/`](web/docs/) is the published documentation site
(docs.solidping.io); [`wiki/`](wiki/) is internal engineering notes. Competitor
comparisons never go in `web/docs/` — they belong in `wiki/competitors/`. The
only competitor-facing pages `web/docs/` carries are the `migrate-from-*`
import guides.

## License

By contributing, you agree your contribution is licensed under the project's
[AGPL-3.0 license](LICENSE).
