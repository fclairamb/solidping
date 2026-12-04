-- v0.65.0 — postgres migration.
--
--   SECTION: status-page-subscriptions   status_pages.show_subscriptions, whether the public page renders the visitor email-subscription widget (spec 2026-12-01-13)

-- ==========================================================================
-- SECTION: status-page-subscriptions (spec 2026-12-01-13)
-- ==========================================================================
-- Additive, with a default, so the previous release's inserts keep working
-- during a rolling deploy. Existing pages keep showing the subscribe widget
-- (true = today's behaviour): owners opt OUT per page.
alter table status_pages add column if not exists show_subscriptions boolean not null default true;
comment on column status_pages.show_subscriptions is 'Whether the public page renders the visitor email-subscription widget (email double opt-in + RSS/Atom link).';
