-- v0.62.0 — sqlite migration.
--
--   SECTION: agent-minimum-version   workers.outdated_since / outdated_event_min_version (issue #1177 part A)

-- ==========================================================================
-- SECTION: agent-minimum-version
-- ==========================================================================
alter table workers add column outdated_since text; -- When the hourly sweep first saw the agent below the minimum agent version. NULL while it is not
alter table workers add column outdated_event_min_version text; -- Minimum version the agent.outdated event was last written against
