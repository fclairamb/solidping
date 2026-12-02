-- v0.62.0 — postgres migration.
--
--   SECTION: agent-minimum-version   workers.outdated_since / outdated_event_min_version (issue #1177 part A)

-- ==========================================================================
-- SECTION: agent-minimum-version
-- ==========================================================================
alter table workers add column outdated_since timestamptz;
alter table workers add column outdated_event_min_version text;
comment on column workers.outdated_since is 'When the hourly sweep first saw the agent below the minimum agent version. NULL while it is not.';
comment on column workers.outdated_event_min_version is 'Minimum version the agent.outdated event was last written against (once per agent and minimum).';
