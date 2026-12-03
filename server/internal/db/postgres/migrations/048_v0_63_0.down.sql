-- v0.63.0 — postgres rollback (parity only; downs are never run in production).

-- SECTION: org-availability-indexes
drop index concurrently if exists results_aggregated_org_period_idx;
--bun:split
drop index concurrently if exists results_raw_org_period_idx;
