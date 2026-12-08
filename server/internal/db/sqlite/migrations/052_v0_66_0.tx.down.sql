-- v0.66.0 — sqlite rollback (parity only; downs are never run in production).

-- SECTION: incident-targets
drop table if exists incident_targets;

-- SECTION: scheduling-review
alter table workers drop column max_pool_hint;
alter table workers drop column fast_lane_reserved;
alter table workers drop column pool_size;
alter table checks drop column phase_offset_moved_at;
alter table checks drop column phase_offset_source;
alter table checks drop column phase_offset;
