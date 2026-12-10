-- v0.67.0 — postgres rollback (parity only; downs are never run in production).

-- SECTION: org-availability-maintenance-indexes
drop index concurrently if exists results_aggregated_org_maint_idx;
--bun:split
drop index concurrently if exists results_raw_org_maint_idx;
