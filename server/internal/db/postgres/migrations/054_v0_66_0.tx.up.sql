-- v0.66.0 — postgres migration.
--
--   SECTION: nested-check-groups   check_groups.parent_uid, groups inside groups (spec 2026-12-08-02, discussion #1257)

-- ==========================================================================
-- SECTION: nested-check-groups (spec 2026-12-08-02, discussion #1257)
-- ==========================================================================
-- A check group can sit under another group of the same organization, at most
-- 3 levels deep (enforced by the service, not here). NULL = top level.
-- Additive only and re-runnable.
alter table check_groups
  add column if not exists parent_uid uuid references check_groups(uid) on delete set null;
comment on column check_groups.parent_uid is 'Parent group (same organization), NULL for a top-level group. At most 3 levels.';
comment on table check_groups is 'Organizational grouping for checks, up to 3 levels deep. A check belongs to zero or one group.';
create index if not exists check_groups_org_parent_idx
  on check_groups (organization_uid, parent_uid) where deleted_at is null;
