# Event catalogue (audit trail)

Every audit fact SolidPing records lives in the **one** org-scoped `events`
table and is read through
[`GET /api/v1/orgs/:org/events`](results-incidents.md#get-apiv1orgsorgevents).
There is deliberately no second audit store: one table, one retention policy,
one UI, one query language.

Events are **append-only**. The single exception is `auth.login_failed`
folding, described below.

## Actor and provenance

| Column / field | Meaning |
|---|---|
| `actorType` | `system` \| `user` \| `api_token` \| `service` |
| `actorUid` (`actorUserUid` as a filter) | The acting user. NULL for system-originated events. |
| `sourceIp` | Client address, bare (no port). NULL when unknown or when `audit.capture_ip` is off. Admin/owner-only in API responses. |
| `userAgent` | Raw `User-Agent`, truncated. Admin/owner-only. |

Emission happens in the **service layer**, never in HTTP middleware, so an
event carries domain meaning ("this policy's name and repeat window changed")
rather than transport trivia ("a PATCH hit this URL"), and internal callers
that never went through HTTP are covered too. Middleware's only job is to
capture the actor and the request provenance onto the context.

## Redaction rules

These are contract, not implementation detail:

- **No secrets, ever.** Password material, token values, API keys, bot tokens,
  webhook URLs, signing secrets and credential blobs are stripped by key name
  (recursively, and case-insensitively) before a payload is written.
- **Update events record changed FIELD NAMES** in `changed_fields`, plus safe
  old→new values in `changes` for non-sensitive **scalar** fields only. A
  sensitive field appears in `changed_fields` and never in `changes` — "the
  webhook secret was rotated" is an audit fact; its value is not.
- **Token events store the token's name and prefix**, never its value.
- **`config.applied` stores summary counts**, never the manifest body.
- Strings are truncated and nesting is bounded, so a config payload cannot be
  smuggled in under an innocuous key name.

## Common payload keys

| Key | Meaning |
|---|---|
| `target_type` / `target_uid` / `target_name` | What the event is about |
| `impersonated_by` | UID of the super admin who acted through an impersonation token. Present on EVERY event written under such a token (the actor is then the impersonated user), absent otherwise |
| `changed_fields` | Sorted names of the fields an update touched |
| `changes` | `{field: {from, to}}` for the non-sensitive scalar subset |

## Families

### `auth.*` — admin/owner-only

| Type | Payload highlights |
|---|---|
| `auth.login_succeeded` | `auth_method`, `email`, `role` |
| `auth.login_failed` | `email`, `reason`, `count`, `first_at`, `last_at` |
| `auth.logout` | — |
| `auth.token_created` | `token_kind` (`pat` / `agent_enrollment` / `oauth_grant`), `token_name`, `token_prefix`; for an OAuth grant: `client_id`, `scope`, `resource`, `grant_type` |
| `auth.token_revoked` | `token_kind`, `token_name`; for an OAuth grant: `client_id`, `scope` |
| `auth.token_misuse` | `token_kind`, `reason`, `client_id` (the grant's owner), `presented_client_id` (who tried) |
| `auth.email_changed` | `old_email`, `new_email`, `changed_by` (`self` or `super_admin`); actor = the user or the super admin, target = the user, recorded in every org the user belongs to |
| `auth.username_changed` | `old_username`, `new_username` (empty when unset); actor = target = the user, recorded in every org the user belongs to |
| `auth.password_reset` | `email`, `trigger` (`cli`); system actor, target = the user, recorded in every org the user belongs to. Emitted by `solidping admin reset-password` |
| `auth.super_admin_changed` | `email`, `granted` (bool), `source` (`oidc`), `groups` (the matching IdP groups on a grant); actor = target = the user, recorded in the org the user logged into. Emitted by the OIDC super-admin group sync (spec 2026-11-21-02) |
| `auth.impersonation_started` | `auth_method` (`impersonate`), `email` / `role` (the target), `impersonator_email`, `expires_at`; actor = the super admin, target = the impersonated user, recorded in the target's org |

**OAuth / MCP grants.** Completing the OAuth authorization-code exchange
(`internal/oauth`) hands an external client the right to act as a user, in an
org, for a set of scopes — an access grant, so it is recorded as
`auth.token_created` with `token_kind: oauth_grant`, attributed to the user who
consented. Revoking it (RFC 7009) records `auth.token_revoked`.

Two deliberate silences, and one deliberate exception:

- **Refresh rotations are not recorded.** The token endpoint re-mints a pair
  every access-token TTL for the life of the grant; a row per rotation would
  bury the grant that matters under thousands saying nothing new. The grant and
  its revocation are the two facts a reader needs.
- **An unknown or already-revoked token is not recorded.** There is no row, so
  there is no `organization_uid` to scope an org-scoped event to — recording
  one would mean letting an unauthenticated caller write into an org's trail by
  guessing a token. That is the whole of the argument: it is a scoping problem,
  not an oracle one.
- **A WRONG-CLIENT revoke IS recorded**, as `auth.token_misuse`. That branch
  found a row, so the org is known, and "client A presented client B's grant"
  is a leaked token being tried or a confused-deputy bug — precisely what a
  compliance reader wants. The oracle worry does not transfer either: the
  SUCCESS path already writes an event, so anyone who can both call revoke and
  read this trail can already tell a live grant from a dead one. The HTTP
  caller still gets the same indistinguishable 200 RFC 7009 requires; the trail
  is an admin-only surface, the response is not.

  Its actor is `system`, not the grant's owner — that user did not do this, and
  a false accusation in a record people act on is worse than no record.

**`auth_method` values.** Every path that mints a session records one, because
a session IS a `refresh`-type `user_tokens` row and they all go through
`auth.Service.startSession` (enforced structurally by
`TestEverySessionMintingPathGoesThroughStartSession`):

| Value | Path |
|---|---|
| `password`, `ldap`, `passkey` | local first factors |
| `oidc`, `saml`, `github`, `gitlab`, `google`, `microsoft`, `discord`, `slack` | federated connectors, named via `auth.WithLoginMethod` |
| `oauth` | fallback for a connector that did not name itself |
| `invitation`, `registration` | sessions minted by accepting an invite / confirming a registration |
| `switch_org`, `org_session` | sessions minted for another org the user already belongs to, or re-minted because the org itself changed (creation, slug rename) |

A 2FA-completed login appends its **second factor** to the base method, so a
TOTP sign-in reads `password+totp` rather than losing the first factor. The
suffixes are:

<!-- second-factors:begin -->
```text
totp
recovery_code
```
<!-- second-factors:end -->

The block below is the **machine-readable** list of base values, checked for
SET EQUALITY against `auth.authMethods()` by
`TestAdvertisedAuthMethodsAreProducible`. Neither side can drift: a value here
with nothing to emit it fails, and a value the code can emit that is missing
here fails too.

<!-- auth-methods:begin -->
```text
password
ldap
passkey
oidc
saml
github
gitlab
google
microsoft
discord
slack
telegram
oauth
invitation
registration
switch_org
org_session
impersonate
```
<!-- auth-methods:end -->

`impersonate` is the one value never seen on `auth.login_succeeded`: a
super-admin impersonation mints no session, so it is recorded on
`auth.impersonation_started` instead.

A federated login that is NOT admitted to the org (the membership-request
outcome) mints no org-scoped session, and therefore records no login — claiming
one would assert access that was never granted.

**`auth.login_failed` flood control.** This is the one event an
unauthenticated stranger can cause at will, so a naive one-row-per-attempt
implementation would let a credential-stuffing run destroy the very trail
meant to record it. Two independent brakes:

1. **Folding** — repeats of the same `(org, email, source IP)` inside
   `audit.failed_login_fold_window_minutes` (default 10) update a `count` on
   the row already written instead of adding another. One row then reads
   "this address tried this account 47 times between 09:02 and 09:11".
2. **A per-org hourly ceiling** on rows *created*
   (`audit.failed_login_max_per_org_per_hour`, default 60). An attempt that
   rotates the email or IP every time defeats folding by design; the ceiling
   bounds it anyway. Folding stays free once a row exists.

Both live in process memory, so a multi-replica deployment enforces the
ceiling per replica.

An attempt that cannot be resolved to an organization is **not** recorded —
the table is org-scoped and there is no global bucket for a stranger to write
into.

### `member.*`

`member.invited`, `member.joined`, `member.removed`, `member.role_changed`.
Payloads carry `email`, `role`, and for role changes `previous_role`.
`member.role_changed` fires only when the role actually moved.

`member.joined` also covers the memberships a LOGIN creates on the fly, which
is how most seats appear in an SSO org. Its `source` says which admission rule
let the user in: `admin_add`, `invitation`, `org_bootstrap`,
`invitation_at_login`, `slack_workspace`, `email_pattern`, `auto_join_pattern`.

### Configuration families

`integration.*`, `escalation_policy.*`, `oncall_schedule.*`, `status_page.*`,
`maintenance_window.*` — `created` / `updated` / `deleted` each, plus
`org.settings_updated` and `config.applied`.

- `integration.updated` carries `settings_keys_touched` (top-level key **names**
  only) alongside `changed_fields`.
- `maintenance_window.updated` also covers the check-attachment set, with
  `check_count` / `check_group_count`.
- `oncall_schedule.updated` also covers overrides being added or removed:
  `changed_fields` holds `overrides`, with `override_action` (`created` /
  `deleted`), `override_uid`, `override_user_uid`, `override_start_at` and
  `override_end_at` (RFC 3339, UTC). The free-text reason is not recorded.
- `config.applied` carries `manifest`, `created`, `updated`, `deleted`,
  `unmanaged`, `pruned`, `forced`, `errors`.

### `integration.audit_stream.*` — the audit stream of an integration

Recorded by the integrations service (spec 2026-12-16-02). Target = the
integration; actor from the request. A stream always delivers these events
about itself, whatever its selected categories.

| Type | When | Payload (besides the target keys) |
|---|---|---|
| `integration.audit_stream.enabled` | a stream is enabled | `integration_type`, `categories` |
| `integration.audit_stream.updated` | its categories change | `categories_added`, `categories_removed` |
| `integration.audit_stream.disabled` | it is disabled (the last event its receiver gets) | `integration_type` |
| `integration.audit_stream.skipped` | events were not delivered | `reason` (`admin`, `retention`), `from`, `to`, `skipped_count` (capped at 10000, absent for `retention`) |
| `integration.audit_stream.failing` | the org's admins were told the stream has failed for an hour, or reminded (24 h, then weekly). System actor (spec 2026-12-16-04) | `integration_type`, `failing_since`, `consecutive_failures`, `last_error` (capped, no secret), `last_error_status`, `pending_count` (capped at 1000), `reminder` (0 for the first notice) |
| `integration.audit_stream.recovered` | the first delivery after a failing notice. System actor | `integration_type`, `failing_since`, `recovered_at`, `outage_seconds` |

The synthetic `integration.audit_stream.test` event of
`POST .../audit-stream/test` is never written to the trail.

### `region.*` — platform outage notices

Written by the per-minute region sweep (spec 2026-09-25-03), `actorType=system`,
no `checkUid` (one event covers several checks). Never pages; the sweep emails
the org's owners and admins alongside the event.

| Type | Payload highlights |
|---|---|
| `region.offline` | `region`, `regionName`, `since` (last worker beat, RFC3339), `blindChecks`, `reducedChecks`, `checkUids` (blind, capped at 100). Once per org per outage, only for orgs with at least one check that runs nowhere else. |
| `region.recovered` | `region`, `regionName`, `since`, `recoveredAt`, `durationSeconds`. Exactly the orgs that got `region.offline`, once. |

### `check.placement_changed` — automatic re-placement

Written by the per-minute region sweep (spec 2026-09-25-06) when an
automatically placed check is moved off a region that went dark,
`actorType=system`, `checkUid` set, one event per move. Never pages: the
platform routed around its own outage.

| Type | Payload highlights |
|---|---|
| `check.placement_changed` | `from`, `to` (region slugs), `reason` (`region_offline`), `check_uid`, `check_slug`, `check_name`. |

### `check.history_reset` — history deleted before a date

Written when an org admin resets the history of a check
(`DELETE /orgs/:org/checks/:checkUid/results?before=`, issue #1211),
actor-attributed, `checkUid` set. Never pages. The reset deletes the timeline
events of the incidents it deletes, never this event.

| Type | Payload highlights |
|---|---|
| `check.history_reset` | `before` and `effective_before` (RFC3339; the effective date is the end of the rollup bucket `before` falls in), `deleted_results`, `deleted_incidents`, `check_uid`, `check_slug`, `check_name`. |

### `check.template_visibility_changed` — who can read a template

Written when an org admin (a super admin for `listed`) changes the visibility
of a check template (`PUT /orgs/:org/checks/:checkUid/template/visibility`,
spec 2026-12-17-32), actor-attributed, `checkUid` set, only when the value
changes. Never pages.

| Type | Payload highlights |
|---|---|
| `check.template_visibility_changed` | `from` and `to` (`private`, `link`, `listed`), `check_uid`, `check_slug`, `check_name`. |

### `check.sample_unavailable` — a first-boot sample paused

Written by the incident pipeline when it pauses a first-boot sample that never
had a successful run on this server within 10 minutes of its first failure
(spec 2026-12-16-21), `actorType=system`, `checkUid` set, once per pause. Never
pages: the check never worked here, so no incident is opened either.

| Type | Payload highlights |
|---|---|
| `check.sample_unavailable` | `check_uid`, `check_slug`, `check_name`, `check_type`, `first_failure_at` (RFC3339), `error` (the failing result's `output.error`, cut to 500 characters). |

### `org.audit_retention.changed` — the organization's audit retention

Written when an owner changes the audit retention of the organization
(`PATCH /orgs/:org/settings` with `auditRetentionDays`, spec 2026-12-16-32),
only when the effective retention moved. Actor-attributed.

| Type | Payload highlights |
|---|---|
| `org.audit_retention.changed` | `from_days` and `to_days` (the effective retention before and after, 0 = for ever), `source` (`organization` or `server`, after the change). |

### Pre-existing families

`check.*`, `incident.*`, `statuspage.incident.*`,
`statuspage.subscriber.disabled`, `status_update.*`, `org.activation.*` predate
the audit work and are unchanged, except that `check.*` events now carry a real
actor (before, they hardcoded `actor_type=user` and never set `actor_uid`, so
"who deleted this check?" had no answer).

## Filters

`GET /api/v1/orgs/:org/events` accepts `eventType` (exact), `type` (family
prefix), `actorUserUid`, `targetType`, `targetUid` (exact), `target`
(free-text: exact UID or a case-insensitive substring of the captured target
name), `sourceIp`, `since`, `until`, `cursor` and `limit`.

Two of them are role-sensitive, and both fail **closed and quietly**:

- the `auth` family is excluded for a non-admin, whether they filtered for it
  or not;
- `sourceIp` is *ignored* for a non-admin rather than rejected. Withholding the
  column while honouring the predicate would leave the fact just as reachable
  (ask for an address, get a non-empty page), and erroring on it would turn the
  endpoint into an oracle for "am I an admin?".

## Retention

The `events_cleanup` job runs daily and removes events older than
`audit.retention_days` (default **365**), in batches, with a per-run ceiling so
a first sweep on a long-lived installation cannot monopolize a job worker.

Resolution order, at each run: `SP_AUDIT_RETENTION_DAYS` → the global
`audit.retention_days` DB parameter → the koanf value → 365. A value of `0` or
less means **keep forever** and disables the sweep — a supported choice for an
operator under a legal hold.

An organization owner may **raise** the retention of their organization (org
parameter `audit.retention_days`, set through `PATCH /orgs/:org/settings`
`auditRetentionDays`, never through the org parameters API), above the server
window and up to `audit.retention_max_days` (`SP_AUDIT_RETENTION_MAX_DAYS`,
default **1095**, same resolution order; a maximum below the window reads as
the window). A stored value above the maximum is clamped at read time. When
the server keeps everything (window 0) the organization value has no effect.
`audit.EffectiveRetention` is the one resolution, used by the sweep, the
settings API, the evidence pack manifest and the audit streams.

The sweep runs in two steps sharing the batch ceiling: each organization with
its own value at its own horizon (`DeleteOrgEventsBefore`), then every other
organization at the server horizon (`DeleteEventsBeforeExcludingOrgs`). An
organization whose value cannot be parsed is left alone for the run, and a
failure to list the values deletes nothing.

## Configuration

| Key | Env | Default | Effect |
|---|---|---|---|
| `audit.capture_ip` | `SP_AUDIT_CAPTURE_IP` | `true` | When false, `source_ip` is never stored. The user agent is unaffected. |
| `audit.retention_days` | `SP_AUDIT_RETENTION_DAYS` | `365` | Retention window; `<= 0` disables the sweep. |
| `audit.retention_max_days` | `SP_AUDIT_RETENTION_MAX_DAYS` | `1095` | Highest retention an organization owner may set. |
| `audit.failed_login_fold_window_minutes` | `SP_AUDIT_FAILED_LOGIN_FOLD_WINDOW_MINUTES` | `10` | Fold window. |
| `audit.failed_login_max_per_org_per_hour` | `SP_AUDIT_FAILED_LOGIN_MAX_PER_ORG_PER_HOUR` | `60` | Per-org hourly ceiling on created failed-login events. |

Every key is snake_case and therefore unreachable by koanf's env loader; they
are bound by hand in `applyAuditEnv` and listed in `manualReaderEnvVars`.

Server-wide streams (spec 2026-12-16-07), environment only, no system
parameter: `SP_OTEL_AUDIT_ENABLED` / `SP_OTEL_AUDIT_CATEGORIES` (OTLP, through
the server's `SP_OTEL_*` collector, needs `SP_OTEL_ENABLED`) and
`SP_AUDIT_SYSLOG_*` (host, port, transport, CA / client cert / client key
files, server name, framing, facility, app name, hostname, categories; the host
turns it on). The multi-word syslog keys are bound by hand in
`applyAuditSyslogEnv`. Validation (`auditsystem.Validate`) fails the boot with
a message naming the variable.

## Streaming to a SIEM

An integration can stream the trail to a receiver (spec 2026-12-16-02, webhook
first): the `audit_streams` row is a cursor on this table, delivered in
`(created_at, uid)` order, at least once, with the event `uid` as
deduplication key. The wire event is the `GET /events` item as an org admin
reads it, plus `category` and `organization`. Categories are the families
above; `org.activation.*` and `check.ai_usage` are never streamed. A grown
`auth.login_failed` fold is re-delivered with the same `uid` (webhook-id
`<uid>.<count>`): receivers keep the highest `payload.count`. See
`integrations.md` for the API and `../database-model/notifications.md` for the
table. The dashboard sets it up on the webhook form and shows its delivery state
on the integration page (spec 2026-12-16-03); user docs:
`web/docs/docs/features/audit-log.md` § Streaming to a SIEM and
`web/docs/docs/configuration/notifications.md` § Audit events.

Server-wide streams (spec 2026-12-16-07) are `audit_streams` rows with
`system_sink` set (`otlp`, `syslog`) and no organization: they read
`ListEventsAcrossOrganizations` (no org predicate, same `(created_at, uid)`
cursor on `idx_events_created`) and render each event with its own
organization. Reconciled at startup (`auditstream.ReconcileSystemStreams`):
created at now on first enable, cursor kept while on, disabled when off, restarted
at now when turned on again. They record no audit event: failures, recoveries
and retention gaps go to operators as the `audit_stream.failing` notice
(subscribable), or a WARN log line with no subscriber. Code:
`server/internal/auditstream/system.go`, `auditstream/auditsystem/`.
