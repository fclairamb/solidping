# Release an organization back to billing (super admin)

`DELETE /api/v1/system/entitlements/{org}`

Drops the stored entitlements row. The organization immediately
resolves to the deployment-mode defaults, and the next billing push is
applied normally. Releasing an organization that has no stored row is a
no-op (`released: false`), not an error.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Responses

### 200

Entitlements after the release

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `limits` | EntitlementLimits | yes | Per-org numeric limits; null/absent means unlimited. |
| `limits.maxChecks` | integer, nullable | no | Maximum non-internal checks (null = unlimited) |
| `limits.maxUsers` | integer, nullable | no | Maximum organization members (null = unlimited). The deprecated key `maxSsoUsers` is still accepted as a decode-only alias on write; responses always use `maxUsers`. |
| `limits.maxChecksPerMinute` | integer, nullable | no | Aggregate check dispatch rate per minute (null = unlimited) |
| `limits.maxSmsPerMonth` | integer, nullable | no | Outbound SMS per UTC month (null = unlimited) |
| `limits.maxCallsPerMonth` | integer, nullable | no | Outbound voice calls per UTC month (null = unlimited) |
| `limits.maxWhatsappPerMonth` | integer, nullable | no | Outbound WhatsApp template messages per UTC month (null = unlimited) |
| `limits.maxSlos` | integer, nullable | no | Maximum service-level objectives (null = unlimited) |
| `limits.maxAiTokensPerDay` | integer, nullable | no | LLM tokens (input + output) per UTC day for AI-authored js checks (null = unlimited) |
| `limits.maxDiscoveryAgentAddressesPerDay` | integer, nullable | no | Addresses the organization's agents may be asked to scan per UTC day, counted at scan start (null = unlimited) |
| `limits.whiteLabel` | boolean, nullable | no | Whether the organization may hide the "powered by SolidPing" badge on its status pages. Unlike the caps above, null does NOT mean unlimited — it means "use the deployment default" (true self-hosted, false on the SaaS). |
| `source` | string | yes | Where the entitlements came from. `default` / `self-hosted` (no stored row), `billing-service`, `org-admin` (org-scoped write by an org admin) or `admin` (superadmin override). An `admin` row resolves WHOLE-ROW — a null cap means unlimited rather than "inherit the deployment default" — and suppresses billing pushes until released. One of: `default`, `self-hosted`, `org-admin`, `admin`, `billing-service`. |
| `displayName` | string | no |  |
| `displayEmoji` | string | no |  |
| `expiresAt` | string (date-time) | no |  |
| `lastSyncedAt` | string (date-time) | no |  |
| `stale` | boolean | yes |  |
| `usage` | EntitlementsUsage | no |  |
| `usage.checks` | integer | yes |  |
| `usage.checksPerMinute` | number (double) | yes |  |
| `usage.ssoUsers` | integer | yes |  |
| `usage.whatsappThisMonth` | integer | no | Outbound WhatsApp template messages sent in the current UTC month. A persistent counter, not a live count. |
| `usage.smsThisMonth` | integer | no | SMS sent on the instance's credentials in the current UTC month, counted against maxSmsPerMonth. Bring-your-own Twilio sends are not counted. A persistent counter, not a live count. |
| `usage.callsThisMonth` | integer | no | Voice calls placed on the instance's credentials in the current UTC month, counted against maxCallsPerMonth. Bring-your-own Twilio calls are not counted. A persistent counter, not a live count. |
| `checksPerMinute` | EntitlementsChecksPerMinute | no | The organization's scheduled check-execution rate against its MaxChecksPerMinute cap, plus how many executions the rate gate actually skipped today. Always present (it is not behind `?with=usage`), because it drives the over-limit banner on pages that do not need the full usage roll-up. Omitted only when it could not be computed. |
| `checksPerMinute.demand` | number (double) | yes | Sum over enabled, non-deleted, non-internal, non-passive checks of max(1, regions) x 60s / period. Passive types (heartbeat, email) are excluded: they return before the rate gate and consume no execution budget. |
| `checksPerMinute.limit` | integer, nullable | no | Resolved MaxChecksPerMinute cap; null means unlimited. |
| `checksPerMinute.skippedToday` | integer | yes | Check executions deferred by the per-organization rate gate today (UTC), counted across both the in-process worker path and the agent dispatch path. |
| `upgradeUrl` | string | no |  |
| `contactUrl` | string | no | "Ask for more" link shown on the usage page, built from `entitlements.contact_url_template` (`{org}` is the org slug). Typically a `mailto:`. Only mailto, http and https are returned. |
| `applied` | boolean | yes |  |
| `suppressedBy` | string | no | The entitlement source that won, when `applied` is false. Today always `admin`. |
| `message` | string | no | Why the write was not applied, in words. |
| `released` | boolean | no | A stored row was actually removed. False when releasing an organization that had no override. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
