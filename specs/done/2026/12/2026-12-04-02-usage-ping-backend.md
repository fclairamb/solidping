---
model: sonnet
effort: high
pr: install-pings
automerge: false
---

# Send a daily anonymous usage ping ("install pings"), backend

## Problem

SolidPing is self-hosted, so nobody knows how many installs exist, which versions they run or which check types and integrations are used. Decisions about what to build and what to keep are made blind.

## Decisions (taken with the maintainer, 2026-12-04)

- One JSON ping a day to `https://usage.solidping.io/v1/solidping/pings`. The receiver is the public repo `github.com/fclairamb/install-pings`. It may not be live when this merges: a failed send is silent.
- The payload never carries anything a user typed (name, slug, URL, email, label, config). It carries counts, versions and host facts.
- The install identifier is random and permanent.
- The job is named `usage`. First run 12h after the identity is created, then every 24h.
- Opt-out: `SP_I_USE_BUT_DONT_WANT_TO_HELP=true`. Environment only, no UI switch.
- The exact payload is readable by a super admin through the API (the dashboard page is spec `2026-12-04-03`).

## Payload

```json
{
  "schemaVersion": 1,
  "installUid": "8c1f0e0e-5d0b-4e55-9c0a-2f6f1f0c7a11",
  "date": "2026-12-04T10:00:00Z",
  "version": "0.65.0",
  "context": {
    "commit": "0ae8a29ba",
    "firstVersion": "0.65.0", "firstInstalledAt": "2026-12-03T22:00:00Z",
    "deploymentMode": "self-hosted", "dbType": "sqlite", "runtime": "docker",
    "os": "linux", "arch": "amd64", "cpus": 4, "cpuModel": "…",
    "kernel": "6.8.0-45-generic",
    "memoryTotalBytes": 8323432448, "memoryUsedBytes": 123456789
  },
  "metrics": {
    "users": 3, "orgs": 1, "statusPages": 2,
    "checks": 14, "checksByType": { "http": 10, "tcp": 4 },
    "integrations": 3, "integrationsByType": { "slack": 1, "email": 2 },
    "archiveEnabled": false
  }
}
```

`schemaVersion`, `installUid` and `date` are the receiver's envelope. The rest is free and will change: bump `schemaVersion` only when a field changes meaning.

- `version` is at the root: it is the one field every product has.
- `context` describes the install: where and how it runs. Facts, not usage.
- `metrics` says what the install uses: counts, and feature switches such as `archiveEnabled`.

## Proposal

1. **Config** (`server/internal/config/config.go`, `Config` struct at `:785`): add `Usage UsageConfig` with `Disabled bool` (`koanf:"-"`) and `URL string` (`koanf:"url"`, default `https://usage.solidping.io/v1/solidping/pings`, so `SP_USAGE_URL` binds through koanf).
   - Read `SP_I_USE_BUT_DONT_WANT_TO_HELP` by hand in `config.Load`, like `applyPostHogEnv` (`config.go:3847`). Export the name as `EnvUsageOptOut` and add it to `manualReaderEnvVars()` (`envvars.go:92`), or the startup env check reports it as unknown.
   - An opt-out never fails open: `strconv.ParseBool`, and a non-empty value that does not parse disables the ping too.

2. **Package `server/internal/usage`**:
   - `Enabled(cfg) (bool, reason)`. Disabled with reason `opt_out` (the env var), `run_mode` (`cfg.RunMode` is `test` or `demo`) or `dev_build` (`version.Version` is `dev`, its default in `version/version.go:15`).
   - `EnsureIdentity(ctx, db)`: writes four `app_settings` keys with `CreateAppSettingsIfAbsent` (`db/service.go:1801`, safe when several nodes boot together), then reads them back with `GetAppSettings`:
     - `usage.install_uid`: a random UUIDv4;
     - `usage.enrolled_at`: now;
     - `usage.first_installed_at`: now, or the oldest organization's `created_at` when that is more than 1h old (an install that predates this feature);
     - `usage.first_version`: the running version, or empty for an install that predates this feature.
   - `Build(ctx, deps) (Report, error)`: the typed `Report` struct whose JSON is the payload above. It is the only producer of the payload, used by the job and by the API.
   - `Send(ctx, client, url, report) error`: `POST`, `Content-Type: application/json`, `User-Agent` from `version.DefaultUserAgent()`, 10s timeout, a client from `httpclientpool.NewClient` (`httpclientpool/httpclientpool.go:43`) so the outbound proxy settings apply. Any 2xx is a success. The response body is not read beyond draining it.

3. **Metrics**: one new `db.Service` method `GetUsageCounts(ctx)`, implemented in `db/sqlite` and `db/postgres` (and passed through by `db/sysparamseal`, like `app_settings.go`). Soft-deleted rows are excluded everywhere. Users, orgs and status pages are plain counts. Checks and integrations are `GROUP BY type`. `archiveEnabled` is `cfg.Archive.Enabled`.

4. **Type keys never come from user data.** Only a type present in the built-in list is reported under its name: `checkerdef.ListCheckTypes` (`checkers/checkerdef/types.go:689`) for checks, the `ConnectionType` constants (`db/models/integration.go:17-62`) for integrations. Any other type (a plugin can name its own) is summed under `other`.

5. **`version` and `context`**:
   - `os`, `arch`, `cpus`: `runtime.GOOS`, `runtime.GOARCH`, `runtime.NumCPU()`.
   - `cpuModel`, `kernel`: `gopsutil` (`cpu.Info`, `host.KernelVersion`), already a dependency (`checkers/checkhost/sampler.go:8`).
   - `memoryTotalBytes`: `memlimit.EffectiveMemoryBytes()` (`memlimit/memlimit.go:184`, honours a cgroup limit).
   - `memoryUsedBytes`: the process RSS from `meminfo.Collect`, or `runtime.MemStats.Sys` where `/proc` is absent.
   - `runtime`: `runtimeenv.Detect()`. `deploymentMode`: `cfg.Deployment.Mode`. `dbType`: the database type. `version` (root) and `commit`: `version.Get()`. `firstVersion`, `firstInstalledAt`: the identity (step 2).
   - A context fact that cannot be read is omitted (`omitempty`). It never fails the report.

6. **Job**: `JobTypeUsage JobType = "usage"` in `jobs/jobdef/types.go`, a `job_usage.go` in `jobs/jobtypes`, registered in `registry.go:14`. Not publicly creatable (`publicly_creatable_test.go` stays green without touching its allowlist).
   - When `usage.Enabled` is false the run returns nil without sending and **without rescheduling**.
   - Otherwise it runs through `periodicSweep` (`self_rescheduling_sweep.go:57`) with a 24h default interval: build, send, reschedule.
   - A failed build or send is logged at Info with a short reason and the run returns nil. No retry, no operator notice. The next run stays at +24h.
   - After each attempt, store `usage.last_sent_at` and `usage.last_status` (`ok`, or `error: <HTTP status or network error class>`, never a response body) with `SetAppSettings`.

7. **Startup** (`jobs/jobtypes/job_startup.go`, next to `ensureGlobalJob` at `:835`): when enabled, `EnsureIdentity`, then `CreateJob` with `JobOptions{ScheduledAt: max(enrolledAt + 12h, now)}`. Log once at Info: the ping is on, when the next one goes, the docs URL and the opt-out variable. When disabled, log once that it is off and why.

8. **API**: `GET /api/v1/system/usage` in the super admin `systemActions` group (`app/server.go:1941`), handler in `handlers/system/usage.go`:

   ```json
   {
     "enabled": true,
     "disabledReason": "",
     "endpoint": "https://usage.solidping.io/v1/solidping/pings",
     "optOutEnvVar": "SP_I_USE_BUT_DONT_WANT_TO_HELP",
     "nextPingAt": "2026-12-05T10:00:00Z",
     "lastSentAt": "2026-12-04T10:00:00Z",
     "lastStatus": "ok",
     "payload": { }
   }
   ```

   - `payload` is always the output of `usage.Build`, also when disabled, so an operator sees what they refuse. `installUid` is absent from it until the identity exists. The endpoint itself never creates the identity.
   - `nextPingAt` is the `scheduled_at` of the pending `usage` job, absent when there is none.
   - Add the endpoint and its schema to `server/internal/app/openapi/openapi.yaml`.

9. **Docs**:
   - New `web/docs/docs/configuration/usage-ping.md`: why, what is sent (the example payload, field by field), what is never sent, how the receiver treats the IP (hashed with a key that changes daily, never stored), how to read your own payload, how to opt out.
   - `web/docs/docs/configuration/index.md` (observability table near `:323`): rows for `SP_I_USE_BUT_DONT_WANT_TO_HELP` and `SP_USAGE_URL`.
   - `CHANGELOG.md` entry following `wiki/conventions/changelog.md`. It must say the ping is on by default and name the opt-out variable.

## Tests

- `server/internal/usage/report_test.go` (SQLite, and Postgres in the non-short layer):
  - `metrics` match a seeded database, soft-deleted rows excluded, and `archiveEnabled` follows the config;
  - the JSON has exactly the root keys `schemaVersion`, `installUid`, `date`, `version`, `context`, `metrics`;
  - a check and an integration with a type outside the built-in lists are counted under `other`, and their type string is absent from the JSON;
  - **leak test**: seed one of everything with a marker string in every user-entered field (org name and slug, user name and email, check name, slug, URL and config, integration name and settings, status page name and slug, labels), build the report, assert the marker is absent from the JSON. Positive control: the same assertion helper, run on the JSON of the seeded check row itself, must report the marker.
- `server/internal/usage/identity_test.go`: two concurrent `EnsureIdentity` calls end with one UID; a second call changes nothing; a database whose oldest org is 30 days old gets that date and an empty `firstVersion`.
- `server/internal/usage/enabled_test.go`: each of the three disabled reasons, and the enabled case.
- `server/internal/config/usage_env_test.go`: `true`, `1`, `false`, unset, and an unparsable value (disables). `RecognizedEnvVars()` contains `SP_I_USE_BUT_DONT_WANT_TO_HELP` and `SP_USAGE_URL`.
- `server/internal/jobs/jobtypes/job_usage_test.go`, against an `httptest` receiver:
  - enabled: one POST whose body equals `usage.Build`, a new `usage` job pending 24h later, `usage.last_status` is `ok`;
  - receiver answers 500, and receiver unreachable: the run returns nil, the next job is still scheduled, `usage.last_status` starts with `error:`;
  - disabled: no request reaches the receiver and no job is rescheduled.
- `server/internal/jobs/jobtypes/job_startup_usage_test.go`: a fresh database gets one `usage` job scheduled 12h after `usage.enrolled_at`; a restart does not add a second one; disabled creates neither the job nor the identity.
- `server/internal/handlers/system/usage_test.go`: a non super admin gets 403; the super admin gets the payload equal to `usage.Build`; when disabled, `enabled` is false with its reason, `payload` is present without `installUid`, and no `usage.*` key was written.

## To verify

- That `CreateJob`'s dedupe ("type+config+org+pending", `job_startup.go:162`) also matches a job scheduled in the future, so a restart during the first 12h does not stack a second `usage` job.
- How to read the pending `usage` job's `scheduled_at` for `nextPingAt` (`jobsvc.ListJobs`, `jobsvc/service.go:505`, or a small dedicated query).
- Whether a list of every `ConnectionType` already exists. If not, add `AllConnectionTypes()` next to the constants, with a test that fails when a constant is missing from it.
- The exact table names and soft-delete columns for users, organizations and status pages.
