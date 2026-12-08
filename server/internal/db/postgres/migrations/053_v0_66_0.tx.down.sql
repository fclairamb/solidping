-- v0.66.0 — postgres rollback (parity only; downs are never run in production).

-- SECTION: scheduling-review
alter table workers drop column if exists max_pool_hint;
alter table workers drop column if exists fast_lane_reserved;
alter table workers drop column if exists pool_size;
alter table checks drop column if exists phase_offset_moved_at;
alter table checks drop column if exists phase_offset_seconds;
