-- v0.70.0 — postgres migration.
--
--   SECTION: audit-streams   audit_streams table (spec 2026-12-16-02)
--   SECTION: audit-stream-notices   stalled-stream notice schedule (spec 2026-12-16-04)
--   SECTION: check-sample-state   checks.sample_state (spec 2026-12-16-21)

-- ==========================================================================
-- SECTION: audit-streams
-- ==========================================================================
create table if not exists audit_streams (
  uid                   uuid        primary key,
  organization_uid      uuid        references organizations(uid) on delete cascade,
  integration_uid       uuid        references integrations(uid) on delete cascade,
  system_sink           text,
  enabled               boolean     not null default false,
  categories            jsonb       not null default '[]'::jsonb,
  cursor_at             timestamptz not null,
  cursor_uid            text        not null default '',
  fold_state            jsonb       not null default '{}'::jsonb,
  stop_after_at         timestamptz,
  stop_reason           text,
  consecutive_failures  integer     not null default 0,
  failing_since         timestamptz,
  last_error            text,
  last_error_at         timestamptz,
  last_error_status     integer,
  last_error_event_uid  text,
  last_error_event_type text,
  last_success_at       timestamptz,
  next_attempt_at       timestamptz not null,
  lease_owner           text,
  lease_until           timestamptz,
  created_at            timestamptz not null default now(),
  updated_at            timestamptz not null default now(),
  constraint audit_streams_one_target check ((integration_uid is null) <> (system_sink is null))
);

--bun:split

create unique index if not exists audit_streams_integration_idx on audit_streams (integration_uid);

--bun:split

create unique index if not exists audit_streams_system_sink_idx on audit_streams (system_sink);

--bun:split

create index if not exists idx_audit_streams_due on audit_streams (enabled, next_attempt_at);

--bun:split

comment on table audit_streams is 'Delivery of the audit trail of one integration (or, later, of the server) to a SIEM. A cursor on the events table: no outbox.';

--bun:split

comment on column audit_streams.uid is 'Primary key of the stream.';
comment on column audit_streams.organization_uid is 'Owner organization. NULL only for a server-wide stream.';
comment on column audit_streams.integration_uid is 'Integration that receives the events. NULL only for a server-wide stream.';
comment on column audit_streams.system_sink is 'Server-wide sink (otlp, syslog). Always NULL for an integration stream.';
comment on column audit_streams.enabled is 'The admin switch of the stream.';
comment on column audit_streams.categories is 'JSON array of the streamed event categories (the family before the first dot). Never empty when enabled.';
comment on column audit_streams.cursor_at is 'created_at of the last delivered event, or the enable time. Delivery resumes strictly after (cursor_at, cursor_uid).';
comment on column audit_streams.cursor_uid is 'uid of the last delivered event. Empty string at the enable time.';
comment on column audit_streams.fold_state is 'Delivered auth.login_failed rows still inside their fold window: {eventUid: {count, createdAt}}.';
comment on column audit_streams.stop_after_at is 'Set when the stream is being turned off: deliver up to this instant, then stop. NULL when not stopping.';
comment on column audit_streams.stop_reason is 'Why the stream stops: disabled, integration_disabled, integration_deleted. NULL when not stopping.';
comment on column audit_streams.consecutive_failures is 'Failed attempts since the last success.';
comment on column audit_streams.failing_since is 'Time of the first failure of the current run of failures. NULL when not failing.';
comment on column audit_streams.last_error is 'Error of the last failed attempt, capped at 1000 characters, never a secret or a header. NULL when none.';
comment on column audit_streams.last_error_at is 'When the last attempt failed. NULL when none.';
comment on column audit_streams.last_error_status is 'HTTP status of the last failure. NULL when none or not HTTP.';
comment on column audit_streams.last_error_event_uid is 'Event the failed attempt stopped on. NULL when none.';
comment on column audit_streams.last_error_event_type is 'Type of the event the failed attempt stopped on. NULL when none.';
comment on column audit_streams.last_success_at is 'Last attempt that delivered at least one event. NULL before the first.';
comment on column audit_streams.next_attempt_at is 'Earliest next delivery attempt.';
comment on column audit_streams.lease_owner is 'Delivery job holding the stream. NULL when free.';
comment on column audit_streams.lease_until is 'Expiry of the delivery lease. NULL when free.';
comment on column audit_streams.created_at is 'When the stream was created.';
comment on column audit_streams.updated_at is 'When the stream was last modified.';

--bun:split

-- ==========================================================================
-- SECTION: audit-stream-notices
-- When a failing stream told the org's admins (spec 2026-12-16-04).
alter table audit_streams add column first_notice_at timestamptz;

--bun:split

alter table audit_streams add column last_notice_at timestamptz;

--bun:split

alter table audit_streams add column notice_count integer not null default 0;

--bun:split

comment on column audit_streams.first_notice_at is 'When the admins were first told the stream is failing (current run of failures). NULL when no notice is pending recovery.';
comment on column audit_streams.last_notice_at is 'When the last failing notice or reminder was sent. NULL when none.';
comment on column audit_streams.notice_count is 'Failing notices sent in the current run of failures (first notice and reminders). 0 when none.';

--bun:split

-- ==========================================================================
-- SECTION: check-sample-state
-- ==========================================================================
alter table checks add column if not exists sample_state text
  constraint checks_sample_state_check check (sample_state in ('pending', 'ok', 'unavailable'));
comment on column checks.sample_state is 'Sample marker of a check seeded at first boot: pending (never succeeded yet, opens no incident), ok (succeeded once, an ordinary check), unavailable (never succeeded, paused by the server). NULL = not a sample.';
