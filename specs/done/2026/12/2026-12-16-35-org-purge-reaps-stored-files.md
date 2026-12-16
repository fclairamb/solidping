---
model: opus
effort: medium
---

# The 30-day organization purge leaves the organization's stored files in file storage forever

## Problem

Found by the security scan of 2026-12-16 (finding N1). Severity: Low (privacy and retention). No attacker triggers it. Every deleted organization is affected once its 30-day grace ends.

The docs promise that a deleted organization "is kept for 30 days, then purged with everything it owns" (`web/docs/docs/features/account-data.md:49-53`). The purge deletes the database rows, but never the blobs those rows point at:

- `sweepDeletedOrganizations` (`server/internal/jobs/jobtypes/job_state_cleanup.go:276-291`) calls only `PurgeOrganization`.
- `PurgeOrganization` (`server/internal/db/orgpurge.go:66-103`) hard-deletes the org in one transaction. The `files` rows go with it through `files.organization_uid ... on delete cascade` (`server/internal/db/postgres/migrations/001_v0_1_0.up.sql:908`), and nothing calls the storage backend.
- At deletion time, `DeleteOrganization` (`server/internal/handlers/auth/org_delete.go:111-127`) reaps only the logo's `files` row (`DeleteFilesByTopicPrefix`, row only, blob kept) and the result archives (`reapOrgArchives`, `:153-166`, which does delete blobs).
- The only code that deletes a blob is `files.Service.PurgeFile` (`server/internal/handlers/files/service.go:444-465`). It is used for expired reports only (`job_state_cleanup.go:246-250`). The "GC pass" that the comments in `files/service.go:433-434` and `:471-472` mention does not exist.

Once the rows are gone, nothing in the product can find these blobs again. They stay in the local storage directory or the S3 bucket indefinitely:
- browser-check screenshots (captures of the customer's pages, sometimes internal ones);
- uptime reports;
- organization and status-page logos and favicons;
- check-state files of multi-step runs;
- incident and status-update attachments.

Anyone who later reads the storage gets data the product said it had destroyed: an operator, a backup, a misconfigured bucket. No URL can be signed for them any more, so this is not reachable over HTTP.

## Proposal

1. Add a blob reap before the row purge, in `sweepDeletedOrganizations` (`job_state_cleanup.go:276-291`):
   - List every `files` row of the org, soft-deleted ones included: the rows are needed to resolve `file_uri`, and a row soft-deleted earlier still points at a live blob. Add a `db.Service` method if none lists by org without the `deleted_at IS NULL` filter. Page through it with a bound: an org can hold many screenshots.
   - For each row, delete the blob through the backend its own `file_uri` names (`filestorage.GetStorageForURI` + `ParseURI` + `DeleteFile`, as `PurgeFile` does). A file written before an operator switched backends must still be found.
   - Then call `DeletePrefix(ctx, orgUID, group, "")` on the current backend for every org-owned group (`server/internal/handlers/filestorage/filestorage.go:26-53`): `reports`, `screenshots`, `org-logos`, `status-page-assets`, `check-state`, `archives`. This catches blobs that have no row. Never `agent-images`: it lives under the nil org UUID and is not org-owned.
2. Only purge the rows (`PurgeOrganization`) once the reap succeeded. On a storage error, log, skip the org and retry it on the next run, like a failed purge today. An already-missing blob is not an error (`DeleteFile` contract, `filestorage.go:74-77`).
3. Extract the reap into one function (for example `files.ReapOrganization(ctx, db, cfg, orgUID)`), so the job and any future caller share it. Leave `DeleteOrganization`'s immediate reaps as they are. Deletion stays reversible during the 30 days, so blobs must survive until the purge.
4. Update `web/docs/docs/features/account-data.md` ("Deleted organizations") to say the stored files (screenshots, reports, logos, attachments) go with the purge.

## Tests

- `server/internal/handlers/auth/org_purge_test.go` (or a new `job_state_cleanup` test) on a real localfs backend in a temp dir:
  - Seed an org with a screenshot, a report, a status-page logo and an incident attachment, each with its `files` row and blob. Seed one more row soft-deleted beforehand, and one blob with no row in `check-state`. Soft-delete the org with `deleted_at` older than 30 days, then run the sweep.
  - Assert that every one of those blobs is gone from disk and the org's rows are gone. This test fails on main today: the rows go, the blobs stay.
- Positive control in the same test: a second, live org with its own screenshot and report, plus a cached `agent-images` blob. Assert that all of them are still on disk and readable after the sweep.
- Failure path: a backend whose `DeleteFile` fails. The org is not purged (its row still exists) and the next run retries it.
