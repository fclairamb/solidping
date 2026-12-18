# List organizations with their resolved entitlements (super admin)

`GET /api/v1/system/entitlements`

One row per organization: resolved limits, their source, plan display
identity, and the checks-per-minute demand/cap pair so orgs currently
over their execution cap can be spotted without opening each one.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `q` | query | string | no | Case-insensitive substring match on the org slug or name |
| `limit` | query | integer | no | Page size (1-200, default 50) |
| `offset` | query | integer | no |  |

## Responses

### 200

Organizations with resolved entitlements

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of AdminEntitlementsRow | yes |  |
| `data[].limits` | EntitlementLimits | yes | Per-org numeric limits; null/absent means unlimited. |
| `data[].limits.maxChecks` | integer, nullable | no | Maximum non-internal checks (null = unlimited) |
| `data[].limits.maxUsers` | integer, nullable | no | Maximum organization members (null = unlimited). The deprecated key `maxSsoUsers` is still accepted as a decode-only alias on write; responses always use `maxUsers`. |
| `data[].limits.maxChecksPerMinute` | integer, nullable | no | Aggregate check dispatch rate per minute (null = unlimited) |
| `data[].limits.maxSmsPerMonth` | integer, nullable | no | Outbound SMS per UTC month (null = unlimited) |
| `data[].limits.maxCallsPerMonth` | integer, nullable | no | Outbound voice calls per UTC month (null = unlimited) |
| `data[].limits.maxWhatsappPerMonth` | integer, nullable | no | Outbound WhatsApp template messages per UTC month (null = unlimited) |
| `data[].limits.maxSlos` | integer, nullable | no | Maximum service-level objectives (null = unlimited) |
| `data[].limits.maxAiTokensPerDay` | integer, nullable | no | LLM tokens (input + output) per UTC day for AI-authored js checks (null = unlimited) |
| `data[].limits.maxDiscoveryAgentAddressesPerDay` | integer, nullable | no | Addresses the organization's agents may be asked to scan per UTC day, counted at scan start (null = unlimited) |
| `data[].limits.whiteLabel` | boolean, nullable | no | Whether the organization may hide the "powered by SolidPing" badge on its status pages. Unlike the caps above, null does NOT mean unlimited — it means "use the deployment default" (true self-hosted, false on the SaaS). |
| `data[].source` | string | yes | Where the entitlements came from. `default` / `self-hosted` (no stored row), `billing-service`, `org-admin` (org-scoped write by an org admin) or `admin` (superadmin override). An `admin` row resolves WHOLE-ROW — a null cap means unlimited rather than "inherit the deployment default" — and suppresses billing pushes until released. One of: `default`, `self-hosted`, `org-admin`, `admin`, `billing-service`. |
| `data[].displayName` | string | no |  |
| `data[].displayEmoji` | string | no |  |
| `data[].expiresAt` | string (date-time) | no |  |
| `data[].lastSyncedAt` | string (date-time) | no |  |
| `data[].stale` | boolean | yes |  |
| `data[].usage` | EntitlementsUsage | no |  |
| `data[].usage.checks` | integer | yes |  |
| `data[].usage.checksPerMinute` | number (double) | yes |  |
| `data[].usage.ssoUsers` | integer | yes |  |
| `data[].usage.whatsappThisMonth` | integer | no | Outbound WhatsApp template messages sent in the current UTC month. A persistent counter, not a live count. |
| `data[].usage.smsThisMonth` | integer | no | SMS sent on the instance's credentials in the current UTC month, counted against maxSmsPerMonth. Bring-your-own Twilio sends are not counted. A persistent counter, not a live count. |
| `data[].usage.callsThisMonth` | integer | no | Voice calls placed on the instance's credentials in the current UTC month, counted against maxCallsPerMonth. Bring-your-own Twilio calls are not counted. A persistent counter, not a live count. |
| `data[].checksPerMinute` | EntitlementsChecksPerMinute | no | The organization's scheduled check-execution rate against its MaxChecksPerMinute cap, plus how many executions the rate gate actually skipped today. Always present (it is not behind `?with=usage`), because it drives the over-limit banner on pages that do not need the full usage roll-up. Omitted only when it could not be computed. |
| `data[].checksPerMinute.demand` | number (double) | yes | Sum over enabled, non-deleted, non-internal, non-passive checks of max(1, regions) x 60s / period. Passive types (heartbeat, email) are excluded: they return before the rate gate and consume no execution budget. |
| `data[].checksPerMinute.limit` | integer, nullable | no | Resolved MaxChecksPerMinute cap; null means unlimited. |
| `data[].checksPerMinute.skippedToday` | integer | yes | Check executions deferred by the per-organization rate gate today (UTC), counted across both the in-process worker path and the agent dispatch path. |
| `data[].upgradeUrl` | string | no |  |
| `data[].contactUrl` | string | no | "Ask for more" link shown on the usage page, built from `entitlements.contact_url_template` (`{org}` is the org slug). Typically a `mailto:`. Only mailto, http and https are returned. |
| `data[].applied` | boolean | no | Present on write responses only. False when the precedence rule discarded the write — a billing push onto an admin override is accepted with 200 (billing must not error-loop) but changes nothing. |
| `data[].suppressedBy` | string | no | The entitlement source that won, when `applied` is false. Today always `admin`. |
| `data[].message` | string | no | Why the write was not applied, in words. |
| `data[].organizationUid` | string | yes |  |
| `data[].slug` | string | yes |  |
| `data[].name` | string | yes |  |
| `data[].overCheckRate` | boolean | yes | Scheduled check demand exceeds the resolved MaxChecksPerMinute cap. An unlimited cap is never over. |
| `data[].adminOverrideSince` | string (date-time) | no | When the current admin override was written. Absent unless the stored row is admin-sourced. |
| `total` | integer | yes | Organizations matching the search, before paging. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
