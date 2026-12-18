-- v0.72.0 — SQLite migration.
--
-- Frozen once tagged, like every migration: a later change goes in 063.
--
--   SECTION: check-disabled-at   checks.disabled_at

-- ==========================================================================
-- SECTION: check-disabled-at
-- ==========================================================================
-- checks.disabled_at: when the check was last disabled, NULL while it is enabled
alter table checks add column disabled_at text;

-- Checks disabled before this column existed: their last update is the best
-- estimate of when that happened.
update checks set disabled_at = updated_at where enabled = 0 and disabled_at is null;
