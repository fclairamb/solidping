---
sidebar_position: 19
title: Access review
---

# Access review

ISO 27001 Annex A 5.18 asks for periodic access reviews: "show me your last
access review". The access review report gives org admins (owners and admins)
one screen, and one CSV, to answer it. For SOC 2 it gives evidence for CC6.2
and CC6.3; see [Using SolidPing for ISO 27001 and SOC 2](../guides/iso-27001-soc-2.md)
for the other controls SolidPing supports.

Open it from **Organization > Members > Access review** (or the *Access
review* tab of the organization page). Only owners and admins can read it;
anybody else gets "Permission Denied".

## What the report contains

One row per active member of the organization:

| Field | Meaning |
|---|---|
| Role | `owner`, `admin`, `user` or `viewer`, and who granted it when an identity provider did |
| Sign-in methods | The ways the account can actually sign in: `password`, `passkey`, and the linked `google`, `github`, `gitlab`, `microsoft`, `discord`, `oidc`, `saml` or `ldap` identities |
| Two-factor | Whether the member has a second factor (an authenticator app or at least one passkey), with the TOTP flag and the passkey count |
| Joined, last sign-in, last active | When the member joined, last signed in, and was last seen (dashboard session or token use) |
| Tokens | Active personal access tokens the member holds in this organization, and when one was last used |
| OAuth grants | Active OAuth / MCP grants for this organization, and when one was last used |
| Invited by | Who invited the member, when known |

Removed members are not listed. Expired and revoked tokens are not counted.
Opening the report records nothing in the audit log.

## CSV export

**Export CSV** downloads `access-review-ORG-YYYY-MM-DD.csv` (the same data
from the API with `?format=csv`). Columns: `email`, `name`, `role`,
`sign_in_methods` (`;`-separated), `two_factor` (`yes`/`no`), `totp`,
`passkeys`, `joined_at`, `last_sign_in_at`, `last_active_at`, `active_tokens`,
`tokens_last_used_at`, `active_oauth_grants`, `oauth_last_used_at`,
`invited_by`. Times are RFC 3339 UTC. A cell a spreadsheet would read as a
formula (starting with `=`, `+`, `-` or `@`) gets a leading `'`.

## Mark the review done

After reviewing the list, **Mark review done** records an
`org.access_review.completed` event in the [audit log](./audit-log.md) with the
reviewer, the member count, how many members have no second factor, the number
of active tokens and an optional note (up to 2000 characters). The page then
shows "Last review" followed by the date and the reviewer's email. That event is the evidence of the
review.

## Pairing with the two-factor requirement

The "Without 2FA" count is the number of members the organization's
[two-factor requirement](../configuration/authentication.md) would block.
Review the list, turn the requirement on, and mark the review done.

## Evidence pack

The access review is one of the files of the [evidence pack](./evidence-pack.md),
which gathers the evidence of a period for auditors.

## API

- `GET /api/v1/orgs/{org}/access-review` (add `?format=csv` for the export)
- `POST /api/v1/orgs/{org}/access-review/complete` with an optional
  `{ "note": "..." }`, answering `201` with the new `lastReview`.

A compliance collector can read the access review with a read-only
[evidence token](./evidence-api.md), which reaches nothing else.
