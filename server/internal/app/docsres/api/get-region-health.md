# Ghost-region detection report

`GET /api/v1/system/regions/health`

One row per region seen anywhere — in the declared `regions` system parameter, in a check's `regions` array, in a `check_jobs.region`, in a live or previously-live worker's announced region, or in an org agent's bound region — so the caller gets the ghosts and the healthy baseline in one call.

Cloud regions are global: one row per slug, `organization` absent. Private regions (`@<slug>`) are org-relative, so they get one row per (organization, slug) with `organization` set to the org slug: `@paris` in two orgs is two unrelated rows whose checks, jobs and agents are never summed together.

A **ghost** is a slug something depends on (a job or a check reference) that nothing live can serve: `(jobs > 0 || checksReferencing > 0) && liveWorkers == 0`. A declared region with zero live workers and zero references is dark but unused, not a ghost — the alarm condition is work assigned to nobody, not an idle region.

For a cloud region, `liveWorkers` reuses the exact prefix rule the scheduler claims jobs with (`workerRegion` has the slug as a prefix, so a `us` job is served by a `us-1` worker) and the same liveness window as the region capability report; system agents count here, through their worker row. `lastWorkerSeenAt` spans every matching worker, soft-deleted included, so it dates when the region actually went dark. For a private region, `liveWorkers` counts that org's active agents bound to exactly that slug and seen within the same window (the predicate an agent claims with), and `lastWorkerSeenAt` is their latest `lastSeenAt`, revoked agents included. NULL-region (any-region) jobs never count toward any row — they are claimable by every cloud worker by construction.

Read-side companion of `POST /system/regions/migrate`: its output names exactly the `from` slugs a migration should target. Cheap and unpaginated — a handful of bounded scans, not a query per region. Super-admin only.

## Authentication

`Authorization: Bearer <token>`.

## Responses

### 200

Ghost-region detection report

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `regions` | array of RegionHealthRow | yes |  |
| `regions[].slug` | string | yes |  |
| `regions[].organization` | string | no | Slug of the organization owning a private (`@`) region. Absent for a cloud region. Private slugs are org-relative, so a private row is identified by (organization, slug). |
| `regions[].declared` | boolean | yes | Whether the slug is present in the `regions` system parameter (always false for a private region). |
| `regions[].liveWorkers` | integer | yes | Cloud region: non-deleted workers within the liveness window whose announced region has this slug as a prefix. Private region: the org's active agents bound to exactly this slug and seen within the liveness window. |
| `regions[].awakeWorkers` | integer | yes | Subset of `liveWorkers` seen within the base liveness window (5 minutes), whatever idle window they declared. The difference is workers asleep within their declared `maxIdleSeconds` (a dozing phone agent): the region is not dark, but nothing runs its jobs until one wakes up. |
| `regions[].lastWorkerSeenAt` | string (date-time), nullable | yes | Cloud region: max `lastActiveAt` across every matching worker, including soft-deleted ones. Private region: max `lastSeenAt` across the org's agents bound to the slug, including revoked ones. Dates when the region went dark. |
| `regions[].checksReferencing` | integer | yes | Distinct, non-deleted checks whose `regions` array names this slug (for a private region, only the owning org's checks). |
| `regions[].jobs` | integer | yes | check_jobs rows carrying this slug (for a private region, only the owning org's jobs). NULL-region jobs are never counted. |
| `regions[].jobsOverdue` | integer | yes | Subset of `jobs` whose `scheduledAt` has already passed. |
| `regions[].oldestOverdueAt` | string (date-time), nullable | yes | Earliest `scheduledAt` among the overdue jobs, null when there are none. |
| `regions[].ghost` | boolean | yes | `(jobs > 0 \|\| checksReferencing > 0) && liveWorkers == 0` — work assigned to a region nothing live can serve. |
| `ghostCount` | integer | yes | Count of rows where `ghost` is true. |
| `generatedAt` | string (date-time) | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
