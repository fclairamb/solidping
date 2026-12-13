---
model: opus
effort: high
---

# Access review: who can reach an organization, how, and proof that someone checked

## Source

Issue #1433, part B (label `iso27001`). Annex A 5.18 (access rights) asks for access to be reviewed
at planned intervals, and auditors ask "show me your last access review": the list that was looked
at, who looked at it, when, and what changed. Part A (requiring 2FA) is
`2026-12-13-07-org-require-2fa.md`; this spec reads the enrolment state it defines but does not
depend on its gate, and can ship first.

## Problem

- `GET /orgs/:org/members` (`internal/handlers/members/service.go`, `MemberResponse`) gives email,
  name, role, `joinedAt`, `lastSessionActivityAt` and `lastTokenActivityAt`. It does not say how a
  member signs in, whether they have a second factor, which tokens they hold, or who invited them.
- Tokens are visible only to their owner (`GET /auth/tokens`, `account.tokens.tsx`). An admin cannot
  see that a former contractor still holds a PAT that ran yesterday.
- Pending invitations are a separate page (`organization.invitations.tsx`, stored as state entries
  under `inviteKeyPrefix`), membership requests another.
- Nothing records that a review happened. The audit trail has the individual changes
  (`member.role_changed`, `member.removed`, `auth.token_revoked`) but no "Alice reviewed the 14
  members on 2026-12-13", and the audit trail is pruned by `audit.retention_days`
  (`job_events_cleanup`), so it cannot be the long-term evidence.

## Proposal

### 1. The report

New package `internal/handlers/accessreview` (handler/service split, no `net/http` in the service).
Admin or owner of the org only (`RequireOrgAdmin` chain, like `orgMembersAdmin`).

**Per member** (one row per membership, `deleted_at IS NULL`):

| Field | Source |
|---|---|
| `memberUid`, `userUid`, `email`, `name` | `organization_members` + `users` |
| `role`, `roleSource` (`local` or `oidc_group`) | `organization_members.role`, `role_source` |
| `teams` (names) | `team_members` + `teams` |
| `invitedBy` (email, or null), `joinedAt`, `accountCreatedAt` | `invited_by_uid`, `joined_at`, `users.created_at` |
| `signInMethods` | `password` when `password_hash` is set, one entry per `user_providers.provider_type` (`google`, `oidc`, `saml`, `ldap`, ...), `passkey` when they have one |
| `lastSignInAt`, `lastSignInMethod` | newest refresh row of the user for this org (soft-deleted included), its `created_at` and `method` property (`password+totp`, `oidc`, `passkey`...) |
| `lastActivityAt` | today's `lastSessionActivityAt` (`TokenActivityByUsers`, `users.last_active_at`) |
| `twoFactor` | `{ "totp": bool, "passkeys": n, "recoveryCodesLeft": n, "enrolled": bool }`; `compliant` added when the org requires 2FA (spec 07) |
| `superAdmin` | `users.super_admin` (self-hosted: an instance super admin who is also a member) |
| `activeSessions` | live refresh rows for this org |
| `pats`, `oauthGrants` | counts of live (not revoked, not expired) PATs bound to this org and MCP/CLI OAuth refresh grants for this org, plus `lastTokenUseAt` |
| `findings` | computed flags, below |

**Findings** are what make a 40-row table reviewable in a minute. Each is a stable code with a
localized label:

- `no_2fa`, and `admin_without_2fa` for owners and admins;
- `inactive_90d`: no sign-in and no token use for 90 days (the threshold is a constant, shown);
- `never_signed_in`: member since more than 7 days with no sign-in;
- `token_unused_90d`, `token_never_used` (older than 7 days), `token_no_expiry`;
- `token_without_mfa`: a PAT minted from a single-factor session (the `mfa` property of spec 07;
  absent before it, so the flag only appears once spec 07 has shipped);
- `oidc_admin_role`: admin granted by the OIDC group claim (informational: it is revoked at the next
  sign-in without the group).

**Credentials** (one row per PAT or OAuth grant of a member, for this org): owner email, kind
(`pat` / `oauth`), name or OAuth client name, token prefix (never the value, never the hash),
scopes, `createdAt`, `expiresAt`, `lastUsedAt`, `mfaAtCreation` (PAT only, spec 07).

**Pending access**: open invitations (email, role, invited by, sent at, expires at) and pending
membership requests (email, requested at).

**Policy summary**: whether 2FA is required and its source (spec 07), the session maximum duration
(`auth.session_max_duration`), the auto-join email pattern, which sign-in providers are enabled on
the instance, and the date and reviewer of the last completed review.

**Not included**: notification contacts, IP addresses (the audit log has them, subject to
`audit.capture_ip`), anything secret. In SaaS, instance super admins who are not members are not
listed (operator access is covered by the terms of service); self-hosted instances list them in the
policy summary, because there the operator is the customer. See To verify.

### 2. API

Lists wrapped in `{ "data": [...] }`, camelCase, `$uid` paths:

- `GET /api/v1/orgs/:org/access-review`: the policy summary, counts per finding, and the generation
  time. Not a list.
- `GET /api/v1/orgs/:org/access-review/members`: `{ "data": [member rows] }`. Filters: `finding`
  (comma-separated, singular form), `role`, `q`.
- `GET /api/v1/orgs/:org/access-review/credentials`: `{ "data": [credential rows] }`.
- `GET /api/v1/orgs/:org/access-review/pending`: `{ "data": [invitations and requests] }`, each with
  a `kind`.
- Each of the three lists accepts `?format=csv`: `text/csv; charset=utf-8`, header row, one row per
  item, list fields joined with `;`, timestamps RFC 3339 UTC, a UTF-8 BOM so spreadsheet tools read
  accents, `Content-Disposition: attachment; filename="<org>-access-review-<kind>-<YYYY-MM-DD>.csv"`.
  Cells starting with `=`, `+`, `-` or `@` are prefixed with `'` (CSV injection: names and emails
  are user-supplied).
- One query per section, never per member: extend `TokenActivityByUsers` into a single
  per-org loader, and test the query count (there is a precedent in
  `invite_lookup_query_count_test.go`).
- A PAT may read these routes (compliance tooling pulls the CSV). An MCP tool is out of scope.

### 3. Completing a review

The review itself is done with tools that already exist: the admin changes a role, removes a
member, revokes an invitation, or revokes a token from the report screen, and each of those writes
its own audit event as today. What is new is the record at the end.

- New table `access_reviews` (a `SECTION:` in the current unreleased migration file of each
  engine, per `wiki/conventions/database.md`; never a file a tag contains):
  `uid`, `organization_uid`, `reviewer_user_uid`, `completed_at`, `note` (text, max 2000),
  `member_count`, `credential_count`, `pending_count`, `findings` (jsonb: count per code),
  `changes` (jsonb: counts of role changes, removals, token and invitation revocations made by the
  reviewer since the review was started), `started_at`, `snapshot_file_uid`, `snapshot_sha256`.
  A separate table on purpose: the audit trail is pruned by retention, the review records are not
  (they go when the org is deleted, and are in the org's data export).
- `POST /api/v1/orgs/:org/access-reviews` with `{ "startedAt": "...", "note": "..." }`:
  - recomputes the full report at completion time and stores it as a JSON snapshot through the
    files subsystem (`internal/handlers/files`, attachment topic
    `organizations/<uid>/access-reviews/<review uid>`, private: admin read only), with its SHA-256;
  - counts the reviewer's changes between `startedAt` (set by the client when the review screen
    opened, clamped to at most 7 days back) and now, from the audit events of this org;
  - writes the row and an `org.access_review_completed` audit event (reviewer, counts, review uid).
  - Dashboard session only: refused to PATs and MCP credentials (add the route to
    `patForbiddenRoutes` and the MCP credential guard), and to impersonation tokens
    (`IMPERSONATION_FORBIDDEN`), because the record is a personal attestation by the reviewer.
- `GET /api/v1/orgs/:org/access-reviews`: `{ "data": [...] }`, newest first.
- `GET /api/v1/orgs/:org/access-reviews/:uid/snapshot`: the stored JSON, and `?format=csv` renders
  its member section, so the exact list that was reviewed can be handed to an auditor months later.

### 4. Review interval and reminders

- Org setting `accessReviewIntervalDays` (0 = no reminders, else 30, 90, 180 or 365; default 0) in
  `OrgSettingsResponse` / `UpdateOrgSettingsRequest`, stored as an org parameter.
- A daily job emails the owners and admins once when a review is due (no review yet, or the last
  one older than the interval), and again only after another interval. Locale per recipient, email
  preview fixture.
- The Members page shows "Access review due" when it is.

### 5. Dashboard

- New route `organization.access-review.tsx` (Organization menu, admins only), mobile usable:
  - header: last review (date, reviewer, link to its snapshot), next due date, "Download CSV" for
    each section;
  - finding chips with counts that filter the table;
  - members table: the fields above, sortable by last sign-in; row actions are the existing ones
    (change role, remove member) as ghost icon buttons, plus a link to the member's credentials;
  - credentials tab: revoke button per token (new admin route, below);
  - pending tab: revoke invitation (existing), approve or reject a request (existing);
  - "Complete review" opens a dedicated route (not a modal, per the UI conventions) with the counts
    of changes made, a note field and a confirm button.
- Past reviews list under the same page.
- Components from the design reference only; add any missing primitive to it.
- Every string in en, fr, de, es, zh.

### 6. Revoking another member's token

An admin needs to revoke a token they do not own, which no route does today:

- `DELETE /api/v1/orgs/:org/access-review/credentials/:uid` (admin or owner). Only for a PAT or
  OAuth grant bound to this org; a token bound to another org is `NOT_FOUND` (no disclosure).
  Evicts the PAT cache through the existing revocation path (`RevokeToken` internals, broadcast to
  replicas), writes `auth.token_revoked` with `revoked_by` and the owner, and emails the owner.
- Refused to PATs and impersonation tokens, like section 3.

### 7. Audit log

New event types in `internal/db/models/event.go`, labels in the audit page in five locales:

- `org.access_review_completed`: reviewer, review uid, counts.
- `org.access_review_exported`: a CSV download (section and row count). JSON reads are not audited:
  the dashboard reads them on every visit.
- `auth.token_revoked` gains `revoked_by` when an admin revokes someone else's token.

## Tests

- Service, table-driven: a seeded org with an owner on password+TOTP, an admin on OIDC without 2FA,
  a user on LDAP, a viewer with a passkey only, a member inactive for 100 days, a PAT never used, a
  PAT without expiry, an OAuth grant, an invitation and a membership request. Assert every field and
  every finding, and the absence of a finding on a row that does not deserve it.
- Isolation: tokens, sessions and sign-ins of the same users in **another** org never appear (the
  members of org A who also belong to org B).
- Query count: constant in the number of members.
- CSV: header, BOM, escaping of `=cmd` / `+` / `-` / `@` cells, quotes and newlines in names,
  filename. A golden file.
- Permissions: user and viewer roles get 403; another org's admin gets 403; a PAT may GET and gets
  403 `PAT_FORBIDDEN` on POST review and DELETE credential; impersonation gets
  `IMPERSONATION_FORBIDDEN` on both.
- Completing: snapshot stored, hash matches the stored bytes, change counts match the events made
  after `startedAt`, `startedAt` older than 7 days is clamped, audit event written.
- Admin token revocation: the PAT stops working at once (cache evicted), owner emailed, a token of
  another org is `NOT_FOUND`.
- Reminder job: due, not due, already reminded in this interval, interval 0.
- Postgres and SQLite for the migration and the loaders.
- dash0 Playwright: open the page, filter on `no_2fa`, revoke a token, complete the review, find it
  in the past reviews and download its CSV.

## Docs

- New docs page `web/docs/docs/features/access-review.md`: what the
  report shows, the findings, completing a review, the CSV columns, the reminder.
- `wiki/api-specification/`, `server/internal/app/openapi/openapi.yaml` (the SDKs regenerate from
  it), CHANGELOG.

## To verify

- Super admins in SaaS: confirm with the maintainer that non-member operators stay out of the SaaS
  report (recommended) while self-hosted reports list them.
- Whether refresh rows carry `organization_uid` for every sign-in path (switch-org, invitation,
  registration). If one does not, `lastSignInAt` per org needs the `auth.login_succeeded` events,
  which retention may have pruned: then fall back to the newest refresh row of the user, any org,
  and say so in the field name (`lastSignInAnyOrgAt`).
- OAuth grants: confirm the property that binds a grant to an org, and the client display name to
  show.

## Closing the issue

See `2026-12-13-07-org-require-2fa.md`: whichever of the two ships second carries `Closes #1433`,
the other `Part of #1433`.
