-- v0.70.0 — sqlite migration.
--
--   SECTION: audit-streams   audit_streams table (spec 2026-12-16-02)
--   SECTION: audit-stream-notices   stalled-stream notice schedule (spec 2026-12-16-04)
--   SECTION: check-sample-state   checks.sample_state (spec 2026-12-16-21)

-- ==========================================================================
-- SECTION: audit-streams
-- ==========================================================================
-- audit_streams: delivery of the audit trail of one integration to a SIEM (a cursor on events)
create table if not exists audit_streams (
  uid                   text primary key,
  organization_uid      text references organizations(uid) on delete cascade, -- owner org, NULL only for a server-wide stream
  integration_uid       text references integrations(uid) on delete cascade, -- integration receiving the events, NULL only for a server-wide stream
  system_sink           text, -- server-wide sink (otlp, syslog), always NULL for an integration stream
  enabled               integer not null default 0, -- the admin's switch
  categories            text not null default '[]', -- JSON array of the streamed event categories
  cursor_at             text not null, -- created_at of the last delivered event (or the enable time)
  cursor_uid            text not null default '', -- uid of the last delivered event, '' at the enable time
  fold_state            text not null default '{}', -- delivered auth.login_failed rows still in their fold window: {eventUid: {count, createdAt}}
  stop_after_at         text, -- turning off: deliver up to this instant, then stop. NULL when not stopping
  stop_reason           text, -- disabled, integration_disabled, integration_deleted. NULL when not stopping
  consecutive_failures  integer not null default 0, -- failed attempts since the last success
  failing_since         text, -- first failure of the current run of failures, NULL when not failing
  last_error            text, -- error of the last failed attempt (capped), NULL when none
  last_error_at         text, -- when the last attempt failed
  last_error_status     integer, -- HTTP status of the last failure, NULL when none
  last_error_event_uid  text, -- event the failed attempt stopped on
  last_error_event_type text, -- type of that event
  last_success_at       text, -- last attempt that delivered at least one event
  next_attempt_at       text not null, -- earliest next delivery attempt
  lease_owner           text, -- delivery job holding the stream, NULL when free
  lease_until           text, -- lease expiry, NULL when free
  created_at            text not null default current_timestamp,
  updated_at            text not null default current_timestamp,
  check ((integration_uid is null) <> (system_sink is null))
);

--bun:split

create unique index if not exists audit_streams_integration_idx on audit_streams (integration_uid);

--bun:split

create unique index if not exists audit_streams_system_sink_idx on audit_streams (system_sink);

--bun:split

create index if not exists idx_audit_streams_due on audit_streams (enabled, next_attempt_at);

--bun:split

-- ==========================================================================
-- SECTION: audit-stream-notices
-- When a failing stream told the org's admins (spec 2026-12-16-04).
alter table audit_streams add column first_notice_at text;

--bun:split

alter table audit_streams add column last_notice_at text;

--bun:split

alter table audit_streams add column notice_count integer not null default 0;

--bun:split

-- ==========================================================================
-- SECTION: check-sample-state
-- ==========================================================================
alter table checks add column sample_state text
  check (sample_state in ('pending', 'ok', 'unavailable')); -- sample marker of a first-boot seed, NULL = not a sample
