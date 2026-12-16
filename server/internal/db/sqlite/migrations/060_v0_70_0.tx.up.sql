-- v0.70.0 — sqlite migration.
--
--   SECTION: check-sample-state   checks.sample_state (spec 2026-12-16-21)

-- ==========================================================================
-- SECTION: check-sample-state
-- ==========================================================================
alter table checks add column sample_state text
  check (sample_state in ('pending', 'ok', 'unavailable')); -- sample marker of a first-boot seed, NULL = not a sample
