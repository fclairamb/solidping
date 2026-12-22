-- v0.76.0 — Postgres migration.
--
-- Frozen once tagged, like every migration: a later change goes in 065.
--
--   SECTION: inverted-checks   checks.inverted — issue #1732

-- ==========================================================================
-- SECTION: inverted-checks
-- ==========================================================================
-- A check whose condition describes the wrong state: up reports down,
-- down/timeout report up. Error and lifecycle statuses are unchanged.
alter table checks add column if not exists inverted boolean not null default false;

--bun:split

comment on column checks.inverted is 'When true, the meaning of the result is flipped at save time: up reports down, down and timeout report up (warning reports down, error unchanged). False by default.';
