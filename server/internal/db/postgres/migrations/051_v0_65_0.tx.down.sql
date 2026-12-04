-- v0.65.0 — postgres rollback (parity only; downs are never run in production).

-- SECTION: status-page-subscriptions
alter table status_pages drop column show_subscriptions;
