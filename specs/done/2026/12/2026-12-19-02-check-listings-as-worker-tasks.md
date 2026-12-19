---
model: fable
effort: high
pr: own
automerge: false
---

# A check lists what its target holds: listings as worker tasks of the check, with Docker as the first discoverer

GitHub Issue: https://github.com/fclairamb/solidping/issues/1588

## Source

Florent (#1588, then a design review on 2026-12-17 to 2026-12-19). A check type that can list what its target holds (containers of a Docker endpoint, servers of a game panel) should report them from where it runs, private-location agents included, and the server should turn them into suggested checks next to the scan results.

This is the first of three specs for #1588 (A: this one, the backend; B: `2026-12-19-03`, reconciliation of promoted checks; C: `2026-12-19-04`, dashboard and docs). A fourth one, in `specs/backlog/`, moves the existing scan types onto the mechanism.

The issue names broker signals as the model. The code says otherwise (see Problem), and the design below is the one agreed in the review.

## Problem

Code facts, at v0.72.0 (`ce03bad`):

1. **Broker signals never leave the process.** `Signals` is `json:"-"` (`server/internal/checkworker/backend/backend.go`), and an agent's frames do not carry it. Signals cannot carry findings from an agent.
2. **A result is not a transport for a list.** A result field over 64 KiB makes the server refuse the whole agent result (`handlers/agentws/handler.go`, `maxPayloadBytes`). A Docker host with hundreds of containers does not fit.
3. **Worker tasks are the transport that fits.** `workertasks/` runs on every worker and on agents, over signed HTTP routes (`handlers/agenttasks/handler.go`, `MaxBodyBytes` 1 MiB a request), with leases, slices and retries. A crawl is already a check whose run is a task (`crawltask/server.go`).
4. **A task can carry a check's sealed secrets.** `check_jobs.config_sealed` is the region-sealed envelope that `agents.ToAgentJob` (`agents/protocol.go`) ships on the WebSocket, and the agent opens it with the identities the re-wrap executor already receives (`agentmode/agentmode.go`, `wsBackend.UnsealIdentities`). The crawl input does not carry it today, which is a choice of that kind, not a limit of the mechanism.
5. **One active task per check.** `worker_tasks_check_active_idx` is unique on `(check_uid)` among pending and claimed rows (migration `030_v0_41_0`). A listing is per region, so a check that runs in two regions needs another rule.
6. **The `Step` hook of a kind is best-effort.** `workertasks.Service.Step` records the slice, then calls `kind.Step` and only logs its error (`workertasks/service.go`). A page of findings stored from that hook could be lost while the listing still looks complete.
7. **`discovered_checks` belongs to scans.** `job_uid` is NOT NULL, and the upsert identity `idx_discovered_checks_identity_active` skips promoted and dismissed rows and uses the slug. A periodic listing would bring a dismissed row back at each listing and suggest a promoted thing a second time. A rename at the source gives a new row.
8. **An agent returns raw facts, the server builds the check configs.** Spec `2026-10-22-04`, `discoverytask/server.go`: "an agent must never author check configs".
9. **Discovery is admin-only, a check is editable by the user role.** `handlers/discovery/handler.go` against `handlers/checks/handler.go`.
10. **Two places store a result.** `DirectBackend.SubmitResult` (`checkworker/backend/direct.go`) and `workers.Service.RecordResult` (`handlers/workers/service.go`), both through `SaveResultWithStatusTracking`.

## Why a spec

- A new capability of check types, a new task kind with its executor, a schema change on `discovered_checks`, a new table, and a small extension of the worker task mechanism.
- It runs on agents the operator controls, with the credentials of a check.
- Florent said the existing discovery code will most probably move onto this mechanism, so the identity and the lifecycle of a row are defined once here, for scans too.

## Decisions

Decided by Florent in the review:

| # | Decision |
|---|---|
| D1 | Every listing is a worker task of its check. Nothing rides the result frame, and the WebSocket protocol does not change (2026-12-19). His reason: one way to return results, able to carry thousands. |
| D2 | Nothing is added to `check_jobs`, whose rows are rewritten at every claim and release. The listing state has its own table (2026-12-18). |
| D3 | A listing does not follow every run. The setting is `discovery.period` and the column `last_started_at` (2026-12-18). |
| D4 | The number of missed listings before a thing counts as gone is configurable per check, `discovery.goneAfter`. Some devices appear at random: 4 misses with a listing every day is 4 days without seeing the thing (2026-12-19). |
| D5 | Most promoted checks depend on the check that found them, a few are autonomous (2026-12-17). |
| D6 | Docker is the reference discoverer for this spec (2026-12-18). |
| D7 | Scan rows and check rows share one identity and one lifecycle. The former rules of the scans are not kept (2026-12-18). |

Assumed, from the recommendations of the review. Florent has not confirmed them one by one: overrule them in the review of this spec, not during the implementation.

| # | Assumption |
|---|---|
| A1 | An agent lists by default. Its operator refuses with `SP_AGENT_CHECK_DISCOVERY_ENABLED=false`. A listing is one more call to an endpoint the operator already allowed, with the check's own credentials, unlike a LAN scan. |
| A2 | Only an admin turns discovery on or off for a check, or changes its settings. |
| A3 | A dismissed suggestion is remembered until someone restores it. |
| A4 | Gone means a flag. Nothing is paused or deleted. |
| A5 | The setting is a generic config key, not a column of `checks`: it rides export, versions and manifests like `tunnelCheckUid`. |
| A6 | No cap per listing. Pages of 200 findings at most. The cap of 20,000 active rows per organization stays. |
| A7 | Nobody is notified when new things appear. |
| A8 | A promoted check gets a hard dependency on its source when the target of the source hosts the thing, none when the source only lists it. The admin can turn "depends" into "autonomous" at promotion. |
| A9 | A docker check on a container copies the host of its source and depends on it. Running through the source is left to #1589. |
| A10 | Defaults of `goneAfter`: 2 for Docker. Range 1 to 30. |
| A11 | A listing asked with "Discover now" refreshes what is seen and counts no miss, so that `goneAfter` times the period stays a minimum time. |
| A12 | The kind deletes its finished task rows: nothing purges `worker_tasks`, and a listing every 15 minutes is 96 rows a day per check. |

## Proposal

### 1. The capability, in two halves

The half that runs where the check runs, in `server/internal/checkers/checkerdef/` (new `discovery.go`):

```go
// Discoverer is implemented by a checker whose target holds things worth
// checking. Discover runs where the check runs, in a worker task of the
// check, never inside Execute.
type Discoverer interface {
	// Discover returns one page of what the target holds. An empty cursor
	// asks for the first page. Pages are in a stable order.
	Discover(ctx context.Context, config Config, cursor string) (*Findings, error)
}

// Findings is one page of a listing.
type Findings struct {
	Items   []Finding `json:"items"`
	Next    string    `json:"next,omitempty"`    // cursor of the next page; empty on the last one
	Partial bool      `json:"partial,omitempty"` // the target did not give everything
}

// Finding is one thing the target holds, as raw facts.
type Finding struct {
	Key   string         `json:"key"`   // stable identity of the thing at this source
	Label string         `json:"label"` // name shown to a person
	Facts map[string]any `json:"facts"` // what the server half needs to suggest checks
}
```

Limits, constants of `checkerdef`: 200 findings a page (`MaxFindingsPerPage`), key and label 200 bytes each, facts 4 KiB marshalled per finding. A page then stays under the 1 MiB of a task request.

The server half, in `server/internal/discovery/` (which already holds `SuggestContainerChecks`):

```go
// FindingSuggester turns a finding into suggested checks. It runs on the
// server only: an agent never authors a check config (spec 2026-10-22-04).
type FindingSuggester interface {
	Suggest(source *models.Check, region string, finding checkerdef.Finding) []SuggestedCheck
}
```

- `SuggestedCheck` gains `ItemKey` (stable inside the finding: `docker`, `port:8080/tcp`), `Owned` (the fields discovery may update later: `name`, `config.containerName`, `config.port`) and `Relation` (`through`, `depends` or `autonomous`, section 9).
- A registry maps a check type to its suggester (`discovery.RegisterSuggester(checkType, suggester)`).
- `CheckTypeMeta` (`checkerdef/types.go`) gains `SupportsDiscovery bool \`json:"supportsDiscovery"\``, next to `SupportsTunnel`. The API serves it like the other flags.
- A registry test pins that every type with `SupportsDiscovery` has a checker that implements `Discoverer` and a registered suggester, and the reverse.
- `Execute` is untouched in every checker. A listing never runs inside a check run.

### 2. The setting and its gate

A generic config key, read off the raw config map like `tunnelCheckUid` (`checkerdef/tunnel.go`, `TunnelCheckUIDFrom`):

```json
{ "discovery": { "enabled": true, "period": "15m", "goneAfter": 2 } }
```

- `checkerdef.DiscoverySettingsFrom(config map[string]any) (DiscoverySettings, error)` in `checkerdef/discovery.go`. `period`: a Go duration string, default 15 minutes, from 5 minutes to 24 hours. `goneAfter`: an integer from 1 to 30, default given by the check type (`CheckTypeMeta.DefaultGoneAfter`, 2 for Docker).
- Validation, where a check config is validated on create, update, apply and import: the type has `SupportsDiscovery`; the values are in range; the key is refused together with `tunnelCheckUid` (no discoverer supports tunnels yet, and the task input carries no tunnel route). Errors are `VALIDATION_ERROR` on the field `discovery`.
- The typed config of each checker ignores the key, as it ignores `tunnelCheckUid` (comment at `checkerdef/tunnel.go`). The JSON schema of a type with `SupportsDiscovery` (`GET /api/v1/orgs/{org}/check-types/{type}/schema`) declares it the way the schemas declare `tunnelCheckUid`.
- **Admin gate.** A caller below `MemberRoleAdmin` may save a check whose `discovery` key equals the stored one. Adding, changing or removing the key answers `403 FORBIDDEN`. The comparison is on the normalized settings, so a user who saves the form unchanged never clears it. The same rule applies to the API token of a user role and to MCP.

### 3. Migration

Add the section `discovery-from-checks` to the migration file of the next unreleased version, in `server/internal/db/postgres/migrations/` and `server/internal/db/sqlite/migrations/`. `062_v0_72_0` is frozen by the tag v0.72.0, so this is `063_v0_73_0.tx.up.sql` and `.tx.down.sql`, created if they do not exist yet (check with `git tag --contains` as `wiki/conventions/migrations.md` asks, and use the next number if 063 was tagged since). The SQL is in the appendix. It was run up, down and up again on SQLite and on Postgres 16, after the 62 migrations of v0.72.0, with rows shaped like the ones of today. It was not run through the Go migrator.

| Table | Change | Why |
|---|---|---|
| `discovered_checks` | `job_uid` becomes nullable | A row found by a check has no scan behind it. |
| `discovered_checks` | 10 new columns: `source_check_uid`, `item_key`, `relation`, `last_seen_at`, `missing_since`, `missed_listings`, `gone_at`, `dismissed_at`, `applied`, `reconcile_error` | The source check, the identity, the relation, the lifecycle, the reconciliation. |
| `discovered_checks` | `item_key` on every row, filled from the slug for the rows that exist | One identity for scans and checks. |
| `discovered_checks` | one live row per thing | A promoted row and a new suggestion for the same thing could sit side by side. The promoted one stays. |
| `discovered_checks` | `idx_discovered_checks_identity_active` goes, two identity indexes come | One row per thing whatever its state: `(source_check_uid, region, group_key, item_key)` for a check, `(organization_uid, source, region, group_key, item_key)` for a scan. |
| `check_discovery_states` | new table | The listing state of a check in a region. |
| `worker_tasks` | `worker_tasks_check_active_idx` excludes the kind `check_discovery`, which gets `worker_tasks_check_discovery_active_idx` on `(check_uid, region)` | One active listing per check and region, independent of the other tasks of the check. |
| `check_jobs` | nothing | D2. |

SQLite cannot drop NOT NULL, so `discovered_checks` is rebuilt there, as `051_v0_66_0` does for `status_page_resources`. No table references `discovered_checks`, so the rebuild stays in a `.tx` file.

Update `models.DiscoveredCheck` (`db/models/discovered_check.go`), add `models.CheckDiscoveryState`, and extend the PG to SQLite sync (`/sync-pg-to-sqlite` procedure) and its tests.

### 4. When a listing is due

A row of `check_discovery_states` exists per region of a check while its discovery is on. The checks service creates and removes these rows where it reconciles the `check_jobs` rows of a check (create, update, region change, enable, disable, delete), in the same transaction.

After a result is saved, both paths of fact 10 call one function, `listingtask.AfterResult(ctx, job, status)`. It is best-effort, like `baselinecapture.Capture`: its error is logged and never fails the result.

1. In memory, no query: return unless the status is up and `DiscoverySettingsFrom(job.Config)` says enabled. A check without discovery pays nothing.
2. In one transaction, the due statement:

   ```sql
   update check_discovery_states
      set last_started_at = now(), updated_at = now()
    where check_uid = $1 and region = $2
      and (last_started_at is null or last_started_at <= now() - $3::interval)
   returning uid;
   ```

   `$3` is the period. A listing that is not due matches no row and writes nothing: on Postgres the tuple is untouched and no WAL is written (measured). A check at one minute with a period of 15 minutes writes once in 15 results.
3. With a row returned and a private region (`@slug`): `regions.Service.HasLiveAgentWith(ctx, orgUID, region, "check-discovery")`. Without one, set `error = 'no_capable_worker'` on the row, keep the stamp and create no task.
4. Otherwise `workertasks.Service.CreateIfNone` with kind `check_discovery`, the organization, the region and the check, in the same transaction. When it inserts nothing (a listing is still active), roll the stamp back.

Only an up result creates a listing. A source that is down therefore never lists, and never flags anything gone.

The task is created through `workertasks.Service`, so once spec `2026-12-19-01` (task claims on a server signal) is implemented, its `worker_task.available` event wakes the workers of the region. Until then an idle agent finds the task at its next poll, 15 to 18 seconds later, or one idle window later on an agent that set `SP_AGENT_MAX_IDLE`.

**Discover now.** `POST /api/v1/orgs/{org}/checks/{checkUid}/discovery/run`, admin only. For each region of the check (or the one named by the optional body field `region`), the same steps without the period condition. The task payload records `manual: true`. It answers `202` with `{ "data": [ { "region": "@home", "started": true }, { "region": "", "started": false, "reason": "listing_active" } ] }`, and `409 CONFLICT` when discovery is off for the check.

### 5. The task kind

New package `server/internal/listingtask/` (kind, wire types, server hooks, executor), next to `crawltask` and `discoverytask`.

```go
const (
	Kind       = "check_discovery"
	Capability = "check-discovery"
)

// Input is the claim input: the job a check run would receive.
type Input struct {
	Job          agents.AgentJob `json:"job"`
	ParamOverlay map[string]any  `json:"paramOverlay,omitempty"` // in-process worker only, as crawltask does
}

// State is what a slice hands to the next one.
type State struct {
	Cursor  string `json:"cursor"`
	Partial bool   `json:"partial,omitempty"` // a previous page was partial
}

// Page is the output of a step and the body of a finish.
type Page struct {
	Items   []checkerdef.Finding `json:"items"`
	Partial bool                 `json:"partial,omitempty"` // this page or a previous one
}
```

**Extension of the mechanism** (`workertasks/types.go`, `workertasks/service.go`), needed because of fact 6:

- `StepRequest` gains `Output json.RawMessage \`json:"output,omitempty"\``. The mechanism never stores it.
- `TaskKind` gains `AcceptStep func(ctx context.Context, task *models.WorkerTask, req StepRequest) (errorCode string, err error)`. `Service.Step` calls it after `held()` and before `putState`. A non-empty code fails the slice with that code, as `FailSlice` does, and the route answers `422 VALIDATION_ERROR`. An error records nothing and answers 500. Kinds that do not set it behave as today.
- The whole step request stays under `MaxBodyBytes`.

Server hooks, registered like `crawltask` does (`RegisterKind`):

| Hook | What it does |
|---|---|
| `PrepareClaim` | Loads the check and its `check_jobs` row for the region. Returns `workertasks.ErrCancelTask` when the check is deleted or disabled, or when its discovery is off. Builds `Input` with `agents.ToAgentJob(job)`: the public config and the sealed envelope, verbatim. For an in-process worker it adds the param overlay (`checkjobsvc.ParamOverlay`). `SliceBudget`: 30 seconds. |
| `AcceptStep` | Decodes `req.Output` as a `Page`, validates it and records it (`discovery.RecordFindings`, section 7). A refused page returns `payload_rejected`. |
| `Complete` | The same for the last page, then closes the listing (section 7). Returns `payload_rejected` for a refused page. |
| `Fail` | Writes the error code in `check_discovery_states.error` and sets `complete = false`. |
| `End` | Deletes the task row (A12). The state row is the record. |

A slice may run twice (a lease lost after `AcceptStep`): recording a page is idempotent, since it upserts on the identity.

`regions/capabilities.go`: add `check-discovery` to `taskCapabilities`, with its constant in `db/models/worker.go` next to `CapabilityDiscovery`.

### 6. The executor

`listingtask.Executor` implements `tasks.Executor` (`checkworker/tasks/tasks.go`).

- **Registered** in `newCheckWorker` (`checkworker/worker.go`) on every worker. On an agent it is skipped when `SP_AGENT_CHECK_DISCOVERY_ENABLED=false` (new `config.Agent.CheckDiscoveryEnabled`, default true): no executor, no capability, no claim, as for the LAN executor.
- **Builds the checker config as a run does.** It turns `Input.Job` into a check job with `ToCheckJob`, then goes through the function the check runner uses to resolve secrets and build the typed config. It must not copy that code. An agent gets the unseal identities the way the re-wrap executor does.
- **Calls `Discover`** with the cursor of the state, under the slice budget and the egress guard of the task loop. It masks resolved secrets in the facts the way the runner masks `Output`.
- **Reports**: `Step` with `State{Cursor: next, Partial: ...}` and the page as `Output` when there is a next page; `Finish` with the page for the last one; `Fail("list_failed")` on an error of `Discover`. A checker that does not implement `Discoverer` fails with `not_supported`.

### 7. The sink

`discovery.RecordFindings(ctx, db, task, source, page)` runs on the server, the same code for the in-process worker and for an agent.

For each page:

1. **Validates**: at most 200 findings, key and label length, facts size, no duplicate key in the page. An invalid page is refused whole (`payload_rejected`) and stores nothing.
2. **Suggests**: runs the suggester of the source type on each finding. A finding the suggester refuses is skipped and counted.
3. **Upserts** each suggested check on `idx_discovered_checks_identity_check`: `group_key` is the key of the finding, `group_label` its label, `source` the discovery source of the type (`container` for Docker), `relation` as suggested. It refreshes label, name, slug suggestion, type, config and metadata, sets `last_seen_at = now()`, puts `missed_listings` back to 0 and clears `missing_since` and `gone_at`. It never touches `dismissed_at`, `promoted_to_check_uid` or `applied`.
4. **Cap**: a new row is refused past `discoverytask.DefaultInventoryCap` (20,000 active rows per organization). The state gets `error = 'inventory_full'`. Existing rows are still refreshed.

When the task finishes (`Complete`):

5. **Complete or not.** The listing is complete when the last page says `partial: false`. A listing whose page was refused never reaches `Complete`: its slice fails, and after three failures the task fails.
6. **Missed listings**, for a complete listing that is not `manual` (A11). On the rows of this source and region with `deleted_at is null` and `last_seen_at < task.created_at`:

   ```sql
   update discovered_checks
      set missed_listings = missed_listings + 1,
          missing_since   = coalesce(missing_since, now()),
          gone_at         = case when promoted_to_check_uid is not null and missed_listings + 1 >= $goneAfter
                                 then coalesce(gone_at, now()) else gone_at end,
          deleted_at      = case when promoted_to_check_uid is null and dismissed_at is null
                                  and missed_listings + 1 >= $goneAfter
                                 then now() else deleted_at end,
          updated_at      = now()
    where source_check_uid = $1 and region = $2 and deleted_at is null and last_seen_at < $3;
   ```

   A promoted row that reaches `goneAfter` is flagged. An unpromoted one is removed. A dismissed one stays, so the dismissal is remembered if the thing comes back. This statement was run on Postgres as a sketch.
7. **State**: `last_succeeded_at`, `item_count` (things seen in this listing), `complete`, `error` cleared when it went well.
8. **Identical listing.** For a listing of one page, the server keeps a hash of the page in `listing_hash`. When the hash is the one stored and no row of the source and region has `missed_listings > 0`, steps 2 to 4 are replaced by one statement that sets `last_seen_at = now()` on the live rows of the source and region.

An empty and complete list is a valid answer: the target holds nothing.

### 8. Docker, the reference discoverer

- `DockerChecker` (`checkers/checkdocker/`) implements `Discoverer`, whatever the mode of the check (daemon or container): it lists the running containers of the endpoint the check talks to. It builds its client with the checker's own `createClient`, so the egress guard and the socket allow-list apply. It shares the mapping from the API answer with `discovery.ListContainers` (`discovery/container.go`): extract it, do not copy it.
- The Docker API has no cursor. `Discover` lists, sorts by container name and returns the page after the cursor (the last name of the previous page).
- A finding: key `name:<container name>`, label the container name, facts `{name, image, state, status, health, ports: [{private, public, protocol, ip}]}`. The key is the name and not the ID: a container recreated for an image update keeps its name. Compose project and service as an identity are left to #1589.
- The suggester wraps `SuggestContainerChecks` (`discovery/suggest.go`). Each suggestion gets an `ItemKey` (`docker`, `port:<public>/<protocol>`), its `Owned` fields (`name` and `config.containerName` for the docker check; `name` and the port or URL field for a port check) and the relation `depends` (A9). The host of a suggested docker check is copied from the source check.
- Facts are untrusted, from the target as much as from an agent. The suggester validates what enters a config (a container name against `containerNameRe`, a port in range) and drops the rest.
- `CheckTypeMeta` of `docker`: `SupportsDiscovery: true`, `DefaultGoneAfter: 2`.

**A synthetic discoverer for tests.** The `sleep` check (`checkers/checksleep/`, synthetic and excluded from the tally of check types) also implements `Discoverer`: with `discoverCount: N` in its config it lists N things named `thing-0001` to `thing-N`, in pages, and its suggester suggests one `sleep` check per thing with the relation `depends` and the owned field `name`. An optional `discoverLabelSuffix` changes the labels, to test a rename at the source. It gives the unit tests, the "thousands" test and the Playwright specs of spec C a source that needs no Docker.

### 9. The relation of a promoted check to its source

| Relation | Meaning | What promotion does |
|---|---|---|
| `through` | The check cannot run without its source: it uses its endpoint and credentials through a config key that names it, like `mqtt-listen` and its broker check. | Sets the reference key the suggester named and adds a hard dependency. |
| `depends` | The check runs by itself, but the target of the source hosts what it watches. | Adds a hard dependency on the source, through the `dependsOn` of check creation. |
| `autonomous` | The source only listed the thing. | No dependency. |

- `PromoteChecks` (`handlers/discovery/service.go`) applies the relation of the row. The promote request accepts, per row, `relation: "autonomous"` to override a `depends`. No other override.
- Promotion writes in `applied` the owned values it put on the check (`{"name": ..., "config": {...}}`). Spec B reads it.
- A promoted check runs from the region that saw the thing, the rule `checkRegionsOwned` already enforces.
- After promotion the edge is an ordinary dependency. Removing it is a hand edit, and discovery never recreates it.
- A suggestion does not count against `maxChecks`. Promotion goes through `CreateCheck`, which does.
- No type suggests `through` in this spec. The rule is here because the first one that does (#1590) must not change the storage.

### 10. Scans on the shared identity

- `UpsertDiscoveredChecks` (`discovery/persist.go`) upserts on `idx_discovered_checks_identity_scan`. It writes `item_key` (the slug, until the scan suggesters give real keys) and `last_seen_at`. It no longer brings back a dismissed row and no longer suggests a promoted thing again.
- `SoftDeleteCheck` and `SoftDeleteGroup` (`handlers/discovery/service.go`) set `dismissed_at` where they soft-delete today, for scan rows and check rows.
- The list of the rows of a scan hides dismissed rows by default, so the existing Discovery page behaves as it does today.

### 11. API

All under `/api/v1/orgs/{org}`, admin only, declared in `server/internal/app/openapi/openapi.yaml` in the same PR.

- `GET /discovery/checks`: new query parameters `sourceCheckUid` and `state` (`new`, `promoted`, `dismissed`, `gone`, comma-separated; default `new,promoted,gone`). One of `jobUid` and `sourceCheckUid` selects the rows. New row fields: `sourceCheckUid`, `itemKey`, `relation`, `state`, `lastSeenAt`, `missingSince`, `missedListings`, `goneAt`, `dismissedAt`.
- `POST /discovery/checks/{uid}/restore`: clears `dismissed_at`.
- `POST /discovery/checks/promote`: the per-row `relation` override of section 9.
- `GET /discovery/sources`: the checks with discovery on, optionally filtered by `checkUid`. For each: the check (uid, slug, name, type), and per region the state row (`lastStartedAt`, `lastSucceededAt`, `error`, `itemCount`, `complete`) and the counts of rows by state.
- `POST /checks/{checkUid}/discovery/run`: section 4.
- `GET /api/v1/check-types` (`handlers/checktypes/service.go`, not under an organization): `supportsDiscovery` and `defaultGoneAfter`, next to `supportsTunnel`.

### 12. Lifecycle rules

- **Discovery turned off** (key removed or `enabled: false`): the state rows go, an active listing task of the check is cancelled, the unpromoted and undismissed rows of the source are soft-deleted, and `gone_at`, `missing_since` and `missed_listings` are cleared on its promoted rows. Promoted checks keep their dependency. Dismissed rows stay.
- **Source check deleted**: refused with `409 CONFLICT` while a live check was promoted from it with the relation `through`. Otherwise its rows are soft-deleted and the promoted checks run on alone, their dependency edges going with the source as for any check.
- **Promoted check deleted**: its row becomes dismissed and `promoted_to_check_uid` is cleared, so the thing is not suggested again until someone restores it.

### 13. Docs in the same PR

- `web/docs/docs/features/discovery.md`: a "From a check" section (what it is, the setting, the Docker case, dismissing and restoring), with `Since v<the version that ships it>`.
- `web/docs/docs/features/private-locations.md`: the capability `check-discovery` and `SP_AGENT_CHECK_DISCOVERY_ENABLED`. A known limit to state there: a check on a local socket, in a location with two agents, lists two hosts in turn. Such a check wants a location with one agent.
- `web/docs/docs/internal/agent-websocket-protocol.md`: the line that lists the task capabilities gets `check-discovery`. The frame schemas do not change.
- `CHANGELOG.md` through the usual path.

The dashboard is spec C. Until it ships, the feature is usable through the API only, and the existing Discovery page must not change behaviour.

## Out of scope

- Updating a promoted check from later listings, and showing the gone flag on a check (spec B).
- The dashboard (spec C).
- Scan types as check types (backlog spec).
- Notifications about new things (A7).
- A discoverer on a tunneled check: the task input would need the tunnel route that `buildTunnelHops` (`handlers/agentws/handler.go`) assembles for the WebSocket job.
- Compose identity and hints for containers (#1589), Pterodactyl (#1590).

## Tests

- **A positive control for every absence.** A listing that failed, or whose page was refused, flags nothing and counts no miss. A complete one counts one. A thing missed `goneAfter` times in a row is flagged when promoted and removed when not, and one miss fewer does neither. A thing seen again starts from 0.
- **Discover now counts no miss** (A11), and refreshes `last_seen_at`.
- **Both paths.** The same listing through the in-process task client and through the agent task routes gives the same rows.
- **A real target.** A docker check against the Docker daemon of CI lists a container started by the test, on the agent path.
- **Sealed secrets.** A check whose credentials are sealed for an agent lists from that agent, and the server never decrypts on that path.
- **A bad page.** An oversized or malformed page, or one with a duplicate key, fails its slice with `payload_rejected` and stores nothing from it.
- **Thousands.** A `sleep` check with `discoverCount: 5000` gives 25 pages and 5,000 things. The same listing with one page refused three times flags nothing gone.
- **`AcceptStep`.** A kind without it behaves as before. A refused step leaves the task state and slice count untouched. A page accepted twice (lease lost in between) gives the same rows.
- **Old and refusing agents.** An agent that does not report the capability, or with `SP_AGENT_CHECK_DISCOVERY_ENABLED=false`, never claims the kind. With no capable worker in the region, no task is created and the state says `no_capable_worker`.
- **The due decision.** A down result creates nothing. A second up result inside the period creates no task and writes nothing. "Discover now" during a listing creates none and answers `listing_active`. A check without discovery runs no query.
- **Two regions.** A check in two regions lists in both at the same time. A crawl check still has one active task.
- **Check runs untouched.** A check that lists has the same result timing, duration and lane as one that does not.
- **States that stick.** A dismissed row stays dismissed across three listings and comes back with restore. A promoted thing is not suggested again.
- **The relation.** Promotion of a `depends` row creates the hard dependency, and the override creates none. A source that is down rolls up the incidents of its dependents and flags none gone.
- **The admin gate.** A user cannot add, change or remove the key (403), and a save by a user with the key unchanged keeps it.
- **A rename at the source.** A finding with the same key and a new label keeps its rows.
- **Scans on the shared identity.** A scan run twice gives one row per thing. A thing dismissed or promoted is not suggested again by the next scan.
- **The migration**, on SQLite and Postgres through the Go migrator: an existing row keeps its promoted check, a duplicate is folded into it, a row whose promoted check was deleted goes, down then up again works.
- **Task rows.** Finished listing tasks do not stay in `worker_tasks`.
- **Lifecycle.** The three rules of section 12.
- **Registry.** Every type with `SupportsDiscovery` has both halves.

## Open questions

1. **A listing that finds no capable worker keeps its stamp.** Recommended: yes, so it is tried again one period later and the state says why. Alternative: roll the stamp back, which retries at every up result and costs one write and one agent lookup each time.
2. **Paging by step.** Recommended: `Output` on the step request with `AcceptStep`, as above. Alternative: only single-page listings in this spec (the page in the finish body, no change to the mechanism), which caps a source at 200 things until a later spec.

## Resolved open questions

1. A listing that finds no capable worker keeps its stamp: it is tried again one period later and the state says why. (autopilot: recommended answer)
2. Paging by step: `Output` on the step request with `AcceptStep`, as described in the proposal. (autopilot: recommended answer)

## Closing the issue

This spec is part of #1588 and does not close it. The implementing PR body carries `Part of #1588`, never `Closes`. Spec C closes the issue.

## Appendix: the migration SQL

The section to add to the unreleased migration file of each engine. Run as written on SQLite and Postgres 16 (up, down, up again).

### Postgres, up

```sql
-- ==========================================================================
-- SECTION: discovery-from-checks
-- ==========================================================================
-- A check with discovery on lists what its target holds, and the server turns
-- each listed thing into rows of discovered_checks. Rows found by a scan and
-- rows found by a check now share one identity (item_key) and one lifecycle
-- (seen, missing, gone, dismissed): the scans are due to move onto the same
-- mechanism, so nothing here keeps their former rules.
alter table discovered_checks alter column job_uid drop not null;

--bun:split

alter table discovered_checks add column if not exists source_check_uid uuid references checks(uid) on delete cascade;
alter table discovered_checks add column if not exists item_key         text;
alter table discovered_checks add column if not exists relation         text;
alter table discovered_checks add column if not exists last_seen_at     timestamptz;
alter table discovered_checks add column if not exists missing_since    timestamptz;
alter table discovered_checks add column if not exists missed_listings  integer not null default 0;
alter table discovered_checks add column if not exists gone_at          timestamptz;
alter table discovered_checks add column if not exists dismissed_at     timestamptz;
alter table discovered_checks add column if not exists applied          jsonb;
alter table discovered_checks add column if not exists reconcile_error  text;

--bun:split

-- Existing rows: the slug was their identity inside the group, so it becomes
-- their item_key, and the last scan that wrote them is when they were last seen.
update discovered_checks set item_key = slug, last_seen_at = discovered_at where item_key is null;

--bun:split

alter table discovered_checks alter column item_key set not null;

--bun:split

-- A promoted row now stands for its thing and stops a second suggestion. A row
-- whose promoted check was deleted since must not hide the thing for ever: it
-- goes, as a rescan would suggest the thing again today.
update discovered_checks d
   set deleted_at = now(), updated_at = now()
 where d.deleted_at is null
   and d.promoted_to_check_uid is not null
   and exists (select 1 from checks c where c.uid = d.promoted_to_check_uid and c.deleted_at is not null);

--bun:split

-- One live row per thing. Until now a thing could have a promoted row and a
-- new suggestion side by side: the promoted row stays, then the newest one.
update discovered_checks
   set deleted_at = now(), updated_at = now()
 where uid in (
   select uid from (
     select uid, row_number() over (
       partition by organization_uid, source, region, group_key, item_key
       order by (promoted_to_check_uid is not null) desc, updated_at desc, uid
     ) as rn
     from discovered_checks
     where deleted_at is null
   ) ranked
   where rn > 1
 );

--bun:split

-- The former identity covered the unpromoted rows only and used the slug.
drop index if exists idx_discovered_checks_identity_active;

--bun:split

-- One row per thing, whatever its state (new, promoted, dismissed, gone): a
-- listing or a scan upserts on its index, so a dismissed or promoted thing is
-- never suggested twice. Found by a check, the thing belongs to that check.
create unique index if not exists idx_discovered_checks_identity_check
  on discovered_checks (source_check_uid, region, group_key, item_key)
  where source_check_uid is not null and deleted_at is null;

--bun:split

-- Found by a scan, it belongs to the organization, the source and the region.
create unique index if not exists idx_discovered_checks_identity_scan
  on discovered_checks (organization_uid, source, region, group_key, item_key)
  where source_check_uid is null and deleted_at is null;

--bun:split

-- "Found by" and "Gone from source" on a check: the row that promoted it.
create index if not exists idx_discovered_checks_promoted
  on discovered_checks (promoted_to_check_uid)
  where promoted_to_check_uid is not null and deleted_at is null;

--bun:split

comment on column discovered_checks.job_uid is 'Last scan that wrote the row. NULL when a check found it.';
comment on column discovered_checks.source_check_uid is 'Check that listed the thing. NULL for a row found by a scan.';
comment on column discovered_checks.item_key is 'Stable key of the suggested check inside its group, given by the suggester (container, port:8080/tcp). The identity of the row with its group, whatever its state.';
comment on column discovered_checks.relation is 'Relation to the source check that promotion applies: through, depends or autonomous. NULL for a row found by a scan.';
comment on column discovered_checks.last_seen_at is 'Last listing or scan that held the thing.';
comment on column discovered_checks.missing_since is 'First complete listing that did not hold the thing. NULL while it is listed.';
comment on column discovered_checks.missed_listings is 'Complete listings in a row that did not hold the thing. Back to 0 when it is listed again.';
comment on column discovered_checks.gone_at is 'Set on a promoted row when missed_listings reaches the number its source asks for (discovery.goneAfter, Gone from source). NULL while it is listed.';
comment on column discovered_checks.dismissed_at is 'When an admin dismissed the suggestion. The row stays, so that the next listing or scan does not suggest it again. NULL when not dismissed.';
comment on column discovered_checks.applied is 'Owned values discovery last wrote on the promoted check ({"name": ..., "config": {...}}), the base of the three-way comparison. NULL until promoted.';
comment on column discovered_checks.reconcile_error is 'Why the last update of the promoted check was refused. NULL when none.';

--bun:split

-- Listing state of one check in one region. It lives in its own table and not
-- on check_jobs: a check_jobs row is rewritten at every claim and every
-- release, and this state changes once per discovery period. A row exists
-- while discovery is on for the check. The listing itself is a worker_tasks
-- row of the check, created when this row says one is due.
create table if not exists check_discovery_states (
  uid               uuid         primary key default gen_random_uuid(),
  organization_uid  uuid         not null references organizations(uid) on delete cascade,
  check_uid         uuid         not null references checks(uid) on delete cascade,
  region            text         not null default '',
  last_started_at   timestamptz,
  last_succeeded_at timestamptz,
  error             text,
  item_count        integer,
  complete          boolean,
  listing_hash      text,
  created_at        timestamptz  not null default now(),
  updated_at        timestamptz  not null default now()
);

--bun:split

create unique index if not exists check_discovery_states_check_region_idx
  on check_discovery_states (check_uid, region);

--bun:split

create index if not exists check_discovery_states_org_idx
  on check_discovery_states (organization_uid);

--bun:split

comment on table check_discovery_states is 'Listing state of a check with discovery on, per region: when it last listed what its target holds and how that went. Kept out of check_jobs, whose rows are rewritten at every run.';

--bun:split

comment on column check_discovery_states.organization_uid is 'Owner organization.';
comment on column check_discovery_states.check_uid is 'The check that lists.';
comment on column check_discovery_states.region is 'Region the listing runs from, as on discovered_checks: empty for the server itself, @slug for a private region.';
comment on column check_discovery_states.last_started_at is 'When the last listing task was created. The next one is due one discovery period later. NULL when never listed.';
comment on column check_discovery_states.last_succeeded_at is 'Last listing the server recorded. NULL when none yet.';
comment on column check_discovery_states.error is 'Why the last attempt recorded nothing or only a part (no_capable_worker, list_failed, payload_rejected, inventory_full). NULL when it went well.';
comment on column check_discovery_states.item_count is 'Number of things in the last recorded listing. NULL when none yet.';
comment on column check_discovery_states.complete is 'FALSE when the last recorded listing was partial: nothing is flagged gone from it. NULL when none yet.';
comment on column check_discovery_states.listing_hash is 'Hash of the last recorded listing, to skip an identical one. NULL when none yet.';

--bun:split

-- A check has one active task at most (worker_tasks_check_active_idx). A
-- listing is per region, and it must not block, or be blocked by, another
-- task of the same check: the listings get their own rule.
drop index if exists worker_tasks_check_active_idx;

--bun:split

create unique index if not exists worker_tasks_check_active_idx
  on worker_tasks (check_uid) where status in ('pending', 'claimed') and kind <> 'check_discovery';

--bun:split

create unique index if not exists worker_tasks_check_discovery_active_idx
  on worker_tasks (check_uid, region) where status in ('pending', 'claimed') and kind = 'check_discovery';
```

### Postgres, down

```sql
-- SECTION: discovery-from-checks
-- The listing tasks belong to a kind the former server does not know, and the
-- former index allows one active task per check.
delete from worker_tasks where kind = 'check_discovery';

--bun:split

drop index if exists worker_tasks_check_discovery_active_idx;
drop index if exists worker_tasks_check_active_idx;

--bun:split

create unique index if not exists worker_tasks_check_active_idx
  on worker_tasks (check_uid) where status in ('pending', 'claimed');

--bun:split

drop table if exists check_discovery_states;

--bun:split

drop index if exists idx_discovered_checks_promoted;
drop index if exists idx_discovered_checks_identity_scan;
drop index if exists idx_discovered_checks_identity_check;

--bun:split

-- The rows found by a check have no job_uid: they cannot survive the rollback.
-- The checks promoted from them stay.
delete from discovered_checks where source_check_uid is not null;

--bun:split

-- The former model has no dismissed state: a dismissed row was soft-deleted.
update discovered_checks set deleted_at = now(), updated_at = now()
 where deleted_at is null and dismissed_at is not null;

--bun:split

-- The former identity is the slug, among the unpromoted rows: keep the newest.
update discovered_checks
   set deleted_at = now(), updated_at = now()
 where uid in (
   select uid from (
     select uid, row_number() over (
       partition by organization_uid, source, group_key, slug, region
       order by updated_at desc, uid
     ) as rn
     from discovered_checks
     where deleted_at is null and promoted_to_check_uid is null
   ) ranked
   where rn > 1
 );

--bun:split

alter table discovered_checks drop column if exists reconcile_error;
alter table discovered_checks drop column if exists applied;
alter table discovered_checks drop column if exists dismissed_at;
alter table discovered_checks drop column if exists gone_at;
alter table discovered_checks drop column if exists missed_listings;
alter table discovered_checks drop column if exists missing_since;
alter table discovered_checks drop column if exists last_seen_at;
alter table discovered_checks drop column if exists relation;
alter table discovered_checks drop column if exists item_key;
alter table discovered_checks drop column if exists source_check_uid;
alter table discovered_checks alter column job_uid set not null;

--bun:split

create unique index idx_discovered_checks_identity_active
  on discovered_checks (organization_uid, source, group_key, slug, region)
  where deleted_at is null and promoted_to_check_uid is null;
```

### SQLite, up

```sql
-- ==========================================================================
-- SECTION: discovery-from-checks
-- ==========================================================================
-- A check with discovery on lists what its target holds, and the server turns
-- each listed thing into rows of discovered_checks. Rows found by a scan and
-- rows found by a check now share one identity (item_key) and one lifecycle
-- (seen, missing, gone, dismissed): the scans are due to move onto the same
-- mechanism, so nothing here keeps their former rules.
--
-- job_uid becomes nullable and SQLite cannot drop NOT NULL, so the table is
-- rebuilt. No table references discovered_checks, so the rebuild needs no
-- PRAGMA foreign_keys=OFF and can stay in a transaction.
drop table if exists discovered_checks_new;

--bun:split

-- discovered_checks: one suggested check, found by a scan or by a check
create table discovered_checks_new (
  uid                   text primary key,
  organization_uid      text not null references organizations(uid),
  job_uid               text, -- last scan that wrote the row; NULL when a check found it
  source                text not null,
  group_key             text not null,
  group_label           text not null,
  name                  text not null,
  slug                  text not null,
  type                  text not null,
  config                text not null default '{}',
  metadata              text,
  promoted_to_check_uid text references checks(uid),
  discovered_at         text not null default (datetime('now')),
  created_at            text not null default (datetime('now')),
  updated_at            text not null default (datetime('now')),
  deleted_at            text,
  region                text not null default '', -- region that found the row; '' = the server itself, '@slug' = a private region
  source_check_uid      text references checks(uid) on delete cascade, -- check that listed the thing; NULL for a row found by a scan
  item_key              text not null, -- stable key of the suggested check inside its group (container, port:8080/tcp); the identity of the row with its group
  relation              text, -- relation to the source check that promotion applies: through, depends, autonomous; NULL for a row found by a scan
  last_seen_at          text, -- last listing or scan that held the thing
  missing_since         text, -- first complete listing that did not hold the thing; NULL while it is listed
  missed_listings       integer not null default 0, -- complete listings in a row that did not hold the thing; back to 0 when it is listed again
  gone_at               text, -- set on a promoted row when missed_listings reaches the number its source asks for (discovery.goneAfter); NULL while it is listed
  dismissed_at          text, -- when an admin dismissed the suggestion (the row stays); NULL when not dismissed
  applied               text, -- JSON: owned values discovery last wrote on the promoted check; NULL until promoted
  reconcile_error       text -- why the last update of the promoted check was refused; NULL when none
);

--bun:split

-- Existing rows: the slug was their identity inside the group, so it becomes
-- their item_key, and the last scan that wrote them is when they were last seen.
insert into discovered_checks_new (
  uid, organization_uid, job_uid, source, group_key, group_label, name, slug, type,
  config, metadata, promoted_to_check_uid, discovered_at, created_at, updated_at, deleted_at, region,
  item_key, last_seen_at
)
select
  uid, organization_uid, job_uid, source, group_key, group_label, name, slug, type,
  config, metadata, promoted_to_check_uid, discovered_at, created_at, updated_at, deleted_at, region,
  slug, discovered_at
from discovered_checks;

--bun:split

drop table discovered_checks;

--bun:split

alter table discovered_checks_new rename to discovered_checks;

--bun:split

-- A promoted row now stands for its thing and stops a second suggestion. A row
-- whose promoted check was deleted since must not hide the thing for ever.
update discovered_checks
   set deleted_at = datetime('now'), updated_at = datetime('now')
 where deleted_at is null
   and promoted_to_check_uid is not null
   and exists (select 1 from checks c where c.uid = discovered_checks.promoted_to_check_uid and c.deleted_at is not null);

--bun:split

-- One live row per thing: the promoted row stays, then the newest one.
update discovered_checks
   set deleted_at = datetime('now'), updated_at = datetime('now')
 where uid in (
   select uid from (
     select uid, row_number() over (
       partition by organization_uid, source, region, group_key, item_key
       order by (promoted_to_check_uid is not null) desc, updated_at desc, uid
     ) as rn
     from discovered_checks
     where deleted_at is null
   ) ranked
   where rn > 1
 );

--bun:split

-- The indexes went with the old table.
create index idx_discovered_checks_job        on discovered_checks (job_uid)                  where deleted_at is null;
create index idx_discovered_checks_org_source on discovered_checks (organization_uid, source) where deleted_at is null;

--bun:split

-- One row per thing, whatever its state. Found by a check, it belongs to that check.
create unique index idx_discovered_checks_identity_check
  on discovered_checks (source_check_uid, region, group_key, item_key)
  where source_check_uid is not null and deleted_at is null;

--bun:split

-- Found by a scan, it belongs to the organization, the source and the region.
create unique index idx_discovered_checks_identity_scan
  on discovered_checks (organization_uid, source, region, group_key, item_key)
  where source_check_uid is null and deleted_at is null;

--bun:split

create index idx_discovered_checks_promoted
  on discovered_checks (promoted_to_check_uid)
  where promoted_to_check_uid is not null and deleted_at is null;

--bun:split

-- check_discovery_states: listing state of a check with discovery on, per region.
-- Its own table and not columns of check_jobs: a check_jobs row is rewritten at
-- every claim and every release, and this state changes once per discovery
-- period. A row exists while discovery is on for the check. The listing itself
-- is a worker_tasks row of the check, created when this row says one is due.
create table if not exists check_discovery_states (
  uid               text primary key,
  organization_uid  text not null references organizations(uid) on delete cascade, -- owner organization
  check_uid         text not null references checks(uid) on delete cascade, -- the check that lists
  region            text not null default '', -- region the listing runs from; '' = the server itself, '@slug' = a private region
  last_started_at   text, -- when the last listing task was created; the next one is due one discovery period later; NULL when never listed
  last_succeeded_at text, -- last listing the server recorded; NULL when none yet
  error             text, -- why the last attempt recorded nothing or only a part; NULL when it went well
  item_count        integer, -- number of things in the last recorded listing; NULL when none yet
  complete          integer, -- 0 when the last recorded listing was partial; NULL when none yet
  listing_hash      text, -- hash of the last recorded listing; NULL when none yet
  created_at        text not null default current_timestamp,
  updated_at        text not null default current_timestamp
);

--bun:split

create unique index if not exists check_discovery_states_check_region_idx
  on check_discovery_states (check_uid, region);

--bun:split

create index if not exists check_discovery_states_org_idx
  on check_discovery_states (organization_uid);

--bun:split

-- A check has one active task at most (worker_tasks_check_active_idx). A
-- listing is per region, and it must not block, or be blocked by, another
-- task of the same check: the listings get their own rule.
drop index if exists worker_tasks_check_active_idx;

--bun:split

create unique index if not exists worker_tasks_check_active_idx
  on worker_tasks (check_uid) where status in ('pending', 'claimed') and kind <> 'check_discovery';

--bun:split

create unique index if not exists worker_tasks_check_discovery_active_idx
  on worker_tasks (check_uid, region) where status in ('pending', 'claimed') and kind = 'check_discovery';
```

### SQLite, down

```sql
-- SECTION: discovery-from-checks
-- The listing tasks belong to a kind the former server does not know, and the
-- former index allows one active task per check.
delete from worker_tasks where kind = 'check_discovery';

--bun:split

drop index if exists worker_tasks_check_discovery_active_idx;
drop index if exists worker_tasks_check_active_idx;

--bun:split

create unique index if not exists worker_tasks_check_active_idx
  on worker_tasks (check_uid) where status in ('pending', 'claimed');

--bun:split

drop table if exists check_discovery_states;

--bun:split

-- Same rebuild as the up migration, back to job_uid NOT NULL. The rows found
-- by a check have no job_uid and are not copied; the checks promoted from them
-- stay. The former model has no dismissed state: a dismissed row is copied as
-- a soft-deleted one.
drop table if exists discovered_checks_old;

--bun:split

create table discovered_checks_old (
  uid                   text primary key,
  organization_uid      text not null references organizations(uid),
  job_uid               text not null,
  source                text not null,
  group_key             text not null,
  group_label           text not null,
  name                  text not null,
  slug                  text not null,
  type                  text not null,
  config                text not null default '{}',
  metadata              text,
  promoted_to_check_uid text references checks(uid),
  discovered_at         text not null default (datetime('now')),
  created_at            text not null default (datetime('now')),
  updated_at            text not null default (datetime('now')),
  deleted_at            text,
  region                text not null default ''
);

--bun:split

insert into discovered_checks_old (
  uid, organization_uid, job_uid, source, group_key, group_label, name, slug, type,
  config, metadata, promoted_to_check_uid, discovered_at, created_at, updated_at, deleted_at, region
)
select
  uid, organization_uid, job_uid, source, group_key, group_label, name, slug, type,
  config, metadata, promoted_to_check_uid, discovered_at, created_at, updated_at,
  case when dismissed_at is not null and deleted_at is null then datetime('now') else deleted_at end,
  region
from discovered_checks
where source_check_uid is null;

--bun:split

drop table discovered_checks;

--bun:split

alter table discovered_checks_old rename to discovered_checks;

--bun:split

-- The former identity is the slug, among the unpromoted rows: keep the newest.
update discovered_checks
   set deleted_at = datetime('now'), updated_at = datetime('now')
 where uid in (
   select uid from (
     select uid, row_number() over (
       partition by organization_uid, source, group_key, slug, region
       order by updated_at desc, uid
     ) as rn
     from discovered_checks
     where deleted_at is null and promoted_to_check_uid is null
   ) ranked
   where rn > 1
 );

--bun:split

create index idx_discovered_checks_job        on discovered_checks (job_uid)                  where deleted_at is null;
create index idx_discovered_checks_org_source on discovered_checks (organization_uid, source) where deleted_at is null;

--bun:split

create unique index idx_discovered_checks_identity_active
  on discovered_checks (organization_uid, source, group_key, slug, region)
  where deleted_at is null and promoted_to_check_uid is null;
```
