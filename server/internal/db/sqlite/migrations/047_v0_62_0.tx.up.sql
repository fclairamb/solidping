-- v0.62.0 — sqlite migration.
--
--   SECTION: agent-minimum-version   workers.outdated_since / outdated_event_min_version (issue #1177 part A)
--   SECTION: agent-sealing-key-rotation   agents.sealing_public_key / previous_sealing_public_key, agent_sealing_key_history (issue #1177 part B)
--   SECTION: agent-sealing-hybrid   agents.next_sealing_public_key (issue #1177 part C)

-- ==========================================================================
-- SECTION: agent-minimum-version
-- ==========================================================================
alter table workers add column outdated_since text; -- When the hourly sweep first saw the agent below the minimum agent version. NULL while it is not
alter table workers add column outdated_event_min_version text; -- Minimum version the agent.outdated event was last written against

-- ==========================================================================
-- SECTION: agent-sealing-key-rotation
-- ==========================================================================
alter table agents rename column x25519_public_key to sealing_public_key; -- Age recipient the agent's sealed credentials are addressed to
alter table agents add column previous_sealing_public_key text; -- Sealing key the agent replaced, kept while a sealed blob still lists it

-- Fingerprints of every sealing key an agent registered: an agent never reuses one.
-- SQLite has no sha256(): the current key of an existing agent is recorded by
-- its first rotation (same transaction), which is the only time it matters.
create table agent_sealing_key_history (
  agent_uid   text not null references agents(uid) on delete cascade,
  fingerprint text not null,
  created_at  text not null default (datetime('now')),
  primary key (agent_uid, fingerprint)
);

-- ==========================================================================
-- SECTION: agent-sealing-hybrid
-- ==========================================================================
alter table agents add column next_sealing_public_key text; -- Hybrid sealing key waiting for its classic per-agent region to switch
