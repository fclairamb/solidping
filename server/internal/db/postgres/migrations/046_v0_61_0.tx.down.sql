-- v0.61.0 — postgres rollback (parity only; downs are never run in production).

-- SECTION: maintenance-publishing
drop table if exists maintenance_window_status_pages;
alter table maintenance_windows drop column if exists notify_subscribers;
alter table maintenance_windows drop column if exists subscribers_notified_at;
alter table status_pages drop column if exists maintenance_upcoming_days;
alter table status_pages drop column if exists maintenance_past_days;

-- SECTION: agent-self-update
alter table workers drop column if exists agent_runtime;
alter table workers drop column if exists self_updated;
alter table workers drop column if exists image_version;

-- SECTION: integration-last-delivery-error
drop index if exists idx_in_connection;
