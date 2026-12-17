# Migrate every reference to a region slug

`POST /api/v1/system/regions/migrate`

Reassigns a region slug server-wide and across every organization: `checks.regions` is rewritten in one transaction, then each affected check's `check_jobs` are re-materialized under the new slug through the normal reconcile (so the unique `(checkUid, region)` pair, the phase stagger, the plan weight and the schedule are all recomputed).

This exists because renaming a worker region — an `SP_NODE_REGION` / `SP_REGIONS` change, with no check ever edited — leaves every job row under the old spelling, and a worker only claims a job whose region its own region matches by prefix. Those jobs become unclaimable by every worker, silently and forever. The migration is the recovery, and it is server-scope because org-scoped credentials cannot reach the jobs of the other tenants a rename breaks.

`to` must be a declared region (present in the `regions` system parameter) or served by a live worker — migrating to a slug nobody serves would only move the stranding. `from` deliberately need not be declared: cleaning up a slug that no longer exists is the point. A private (`@…`) region may only migrate to another private region, since its sealed configs are encrypted to the private region's agent keys and cannot be re-targeted server-side.

Idempotent: a second call with the same pair finds no references and returns zeros. Super-admin only.

## Authentication

`Authorization: Bearer <token>`.

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `from` | string | yes | The region slug to migrate away from. Need NOT be a declared region — a slug that no longer exists anywhere is the normal case. Example: `"default"`. |
| `to` | string | yes | The region slug to migrate to. Must be declared in the `regions` system parameter or served by a live worker. Example: `"gravelines"`. |
| `dryRun` | boolean | no | When true, returns the full report without writing anything. The numbers are computed from the same pre-state the real run uses, so a dry run and the apply that follows it agree. Default: `false`. |

## Responses

### 200

Migration report (identical shape for a dry run)

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `from` | string | yes |  |
| `to` | string | yes |  |
| `dryRun` | boolean | yes |  |
| `checksUpdated` | integer | yes | Checks the migration touches: their `regions` array was rewritten, they owned a job stranded under `from`, or both. |
| `jobsReassigned` | integer | yes | Stranded `from` jobs that come back to life under `to`. |
| `jobsDeleted` | integer | yes | `from` jobs removed without a replacement — the check does not declare `to`, is disabled, or already owns a `to` job (the unique `(checkUid, region)` case, where the correct job is kept). |
| `byOrg` | map of integer | yes | checksUpdated split by organization slug. |
| `overdueRecovered` | integer | yes | Reassigned jobs whose `scheduledAt` was already in the past — the stranded backlog that starts running again. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 422

Validation error

Body: an `Error` object (`title`, `code`, `detail`).
