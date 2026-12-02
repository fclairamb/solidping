-- v0.62.0 — postgres rollback (parity only; downs are never run in production).

-- SECTION: agent-minimum-version
alter table workers drop column if exists outdated_since;
alter table workers drop column if exists outdated_event_min_version;

-- SECTION: agent-sealing-hybrid
alter table agents drop column if exists next_sealing_public_key;

-- SECTION: agent-sealing-key-rotation
drop table if exists agent_sealing_key_history;
alter table agents drop column if exists previous_sealing_public_key;
alter table agents rename column sealing_public_key to x25519_public_key;
