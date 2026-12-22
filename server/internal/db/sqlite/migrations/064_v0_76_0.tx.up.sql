-- v0.76.0 — SQLite migration.
--
-- Frozen once tagged, like every migration: a later change goes in 065.
--
--   SECTION: inverted-checks   checks.inverted — issue #1732

-- ==========================================================================
-- SECTION: inverted-checks
-- ==========================================================================
-- A check whose condition describes the wrong state: up reports down,
-- down/timeout report up. Error and lifecycle statuses are unchanged.
alter table checks add column inverted integer not null default 0;
