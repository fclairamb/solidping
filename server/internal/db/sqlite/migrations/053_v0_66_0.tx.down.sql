-- v0.66.0 — sqlite rollback (parity only; downs are never run in production).

-- SECTION: scheduling-review
alter table workers drop column max_pool_hint;
alter table workers drop column fast_lane_reserved;
alter table workers drop column pool_size;
alter table checks drop column phase_offset_moved_at;
alter table checks drop column phase_offset_seconds;
