-- v0.66.0 — postgres rollback (parity only; downs are never run in production).

-- SECTION: nested-check-groups
drop index if exists check_groups_org_parent_idx;
alter table check_groups drop column if exists parent_uid;
