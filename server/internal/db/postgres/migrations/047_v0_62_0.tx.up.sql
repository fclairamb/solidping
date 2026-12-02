-- v0.62.0 — postgres migration.
--
--   SECTION: agent-minimum-version   workers.outdated_since / outdated_event_min_version (issue #1177 part A)
--   SECTION: agent-sealing-key-rotation   agents.sealing_public_key / previous_sealing_public_key, agent_sealing_key_history (issue #1177 part B)
--   SECTION: agent-sealing-hybrid   agents.next_sealing_public_key (issue #1177 part C)

-- ==========================================================================
-- SECTION: agent-minimum-version
-- ==========================================================================
alter table workers add column outdated_since timestamptz;
alter table workers add column outdated_event_min_version text;
comment on column workers.outdated_since is 'When the hourly sweep first saw the agent below the minimum agent version. NULL while it is not.';
comment on column workers.outdated_event_min_version is 'Minimum version the agent.outdated event was last written against (once per agent and minimum).';

-- ==========================================================================
-- SECTION: agent-sealing-key-rotation
-- ==========================================================================
alter table agents rename column x25519_public_key to sealing_public_key;
alter table agents add column previous_sealing_public_key text;
comment on column agents.sealing_public_key is 'Age recipient the agent''s sealed credentials are addressed to (its current sealing key).';
comment on column agents.previous_sealing_public_key is 'Sealing key the agent replaced, kept while a sealed blob still lists it (cleared once every blob is re-wrapped).';

create table agent_sealing_key_history (
  agent_uid   uuid        not null references agents(uid) on delete cascade,
  fingerprint text not null,
  created_at  timestamptz not null default current_timestamp,
  primary key (agent_uid, fingerprint)
);
comment on table agent_sealing_key_history is 'Fingerprints of every sealing key an agent registered: an agent never reuses one.';

-- Backfill: the current key of every agent. The fingerprint is the first 8
-- bytes of the SHA-256 of the recipient string, hex (credentials.RecipientFingerprint).
insert into agent_sealing_key_history (agent_uid, fingerprint, created_at)
select uid, substr(encode(sha256(convert_to(sealing_public_key, 'UTF8')), 'hex'), 1, 16), enrolled_at
from agents
where sealing_public_key <> ''
on conflict do nothing;

-- ==========================================================================
-- SECTION: agent-sealing-hybrid
-- ==========================================================================
alter table agents add column next_sealing_public_key text;
comment on column agents.next_sealing_public_key is 'Hybrid (post-quantum) sealing key registered in a per-agent region still sealed to classic keys: it becomes the current key when the region switches.';
