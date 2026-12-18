-- v0.72.0 — Postgres migration.
--
-- Frozen once tagged, like every migration: a later change goes in 063.
--
--   SECTION: check-disabled-at   checks.disabled_at

-- ==========================================================================
-- SECTION: check-disabled-at
-- ==========================================================================
-- When a check was last disabled, so the dashboard can say "Disabled for 2
-- days" instead of the status of its last run.
alter table checks add column if not exists disabled_at timestamptz;

--bun:split

comment on column checks.disabled_at is 'When the check was last disabled. NULL while it is enabled.';

--bun:split

-- Checks disabled before this column existed: their last update is the best
-- estimate of when that happened.
update checks set disabled_at = updated_at where enabled = false and disabled_at is null;
