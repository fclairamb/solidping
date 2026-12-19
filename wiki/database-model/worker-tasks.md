# Worker Tasks

Multi-slice units of work (a website crawl, the listing of a check) that a worker
claims under a lease, runs in slices and reports back. Check scheduling does not
use this table: see `check_jobs` in [checks.md](checks.md). Mechanism:
`server/internal/workertasks`; agent routes: [agents API](../api-specification/agents.md).

### worker_tasks

| Column | Type | Description |
|--------|------|-------------|
| uid | uuid PK | Primary key |
| organization_uid | uuid | FK to organizations (cascade). The claim predicate for org agents |
| kind | text | `crawl`, `check_discovery` (listing of a check), `rewrap`; `discovery` rows are past scan chunks, cancelled with `scans_removed_v0_73_0` by the v0.73.0 migration |
| region | text | Exact region the task is bound to (`@slug` for a private region) |
| check_uid | uuid | FK to checks (cascade). Exactly one of `check_uid` / `job_uid` is set |
| job_uid | uuid | FK to jobs (cascade). A past discovery chunk points at its scan plan |
| payload | jsonb | What to do |
| progress | jsonb | Latest progress reported by `step` |
| status | text | `pending`, `claimed`, `done`, `failed`, `cancelled` |
| worker_uid | text | Holder of the lease |
| lease_until | timestamptz | Lease end; a claimed task past it can be claimed again |
| attempts | integer | Claim count |
| slice_count / slice_failures | integer | Slices run and failed |
| state_file_uid | text | Server-held state of the previous slice |
| units_granted | integer | Units of the kind's quota already granted (crawl) |
| not_before | timestamptz | Earliest claim time |
| run_started_at | timestamptz | First claim |
| error_code | text | Failure code (`expired`, `no_capable_worker`...) |
| created_at / updated_at | timestamptz | Timestamps |

There is no sweeper: a non-terminal task untouched for 24 hours is reported as
failed with `expired` by readers. Listings: see
[discovery API](../api-specification/discovery.md).
