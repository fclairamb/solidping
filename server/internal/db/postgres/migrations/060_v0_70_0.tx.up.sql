-- v0.70.0 — postgres migration.
--
--   SECTION: check-sample-state   checks.sample_state (spec 2026-12-16-21)

-- ==========================================================================
-- SECTION: check-sample-state
-- ==========================================================================
alter table checks add column if not exists sample_state text
  constraint checks_sample_state_check check (sample_state in ('pending', 'ok', 'unavailable'));
comment on column checks.sample_state is 'Sample marker of a check seeded at first boot: pending (never succeeded yet, opens no incident), ok (succeeded once, an ordinary check), unavailable (never succeeded, paused by the server). NULL = not a sample.';
