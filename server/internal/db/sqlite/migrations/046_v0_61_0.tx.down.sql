-- v0.61.0 — sqlite rollback (parity only; downs are never run in production).

-- SECTION: maintenance-publishing
drop index if exists idx_mwsp_status_page;
drop table if exists maintenance_window_status_pages;
alter table maintenance_windows drop column notify_subscribers;
alter table maintenance_windows drop column subscribers_notified_at;
alter table status_pages drop column maintenance_upcoming_days;
alter table status_pages drop column maintenance_past_days;

-- SECTION: agent-self-update
alter table workers drop column agent_runtime;
alter table workers drop column self_updated;
alter table workers drop column image_version;

-- SECTION: integration-last-delivery-error
drop index if exists idx_in_connection;
