# Get organization settings

`GET /api/v1/orgs/{org}/settings`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Responses

### 200

Organization settings

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `registrationEmailPattern` | string | yes | Auto-join email regex; empty when unset. |
| `sessionMaxDurationSeconds` | integer | no | Org-level session max duration override in seconds; omitted when inherited. |
| `defaultEscalationPolicyUid` | string (uuid), nullable | no | Org-wide fallback escalation policy for checks that resolve to no policy of their own (check → group → org default → none). Omitted when unset (legacy behavior). |
| `inheritingCheckCount` | integer | yes | How many live checks currently resolve to no policy of their own — the blast radius of setting or changing the org default. |
| `tracerouteOnFailure` | boolean | yes | Organization default for path-trace-on-failure. Applies to every check whose own `tracerouteOnFailure` is `inherit`. True when the organization has never set it. |
| `availabilityExcludeMaintenance` | boolean | yes | Whether the organization's availability figures leave probes recorded during an active maintenance window out: the dashboard (glance strips, the 24h / 7d / 30d tiles, the check page strip and table), the availability API, badges and the uptime report email. True when the organization has never set it. Status pages and SLOs keep their own setting. |
| `reminderIntervalSeconds` | integer | yes | Organization default reminder interval in seconds for every check whose own `reminderIntervalSeconds` is `null`. 0 (off) when the organization has never set it. Example: `0`. |
| `statusPageAllowedEmbedOrigins` | array of string | yes | Origins allowed to frame this organization's public status pages, rendered into the page's `Content-Security-Policy: frame-ancestors` after `'self'`. Empty when only the SolidPing origin itself may frame them. See the security headers documentation. |
| `requireTwoFactor` | boolean | no | Whether every member must have a second factor (an authenticator app or a passkey) to use the organization. A member without one gets 403 `TWO_FACTOR_REQUIRED` on the organization's endpoints until they set one up. True when the server-wide `auth.require_two_factor` switch enforces it. |
| `requireTwoFactorEnforcedByServer` | boolean | no | True when the server-wide `auth.require_two_factor` switch (`SP_AUTH_REQUIRE_TWO_FACTOR`) enforces two-factor authentication in every organization: `requireTwoFactor` cannot be turned off. |
| `membersWithoutTwoFactor` | integer | no | How many members have no second factor: those the requirement blocks, or would block once turned on. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
