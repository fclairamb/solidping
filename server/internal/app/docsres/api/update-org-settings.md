# Update organization settings

`PATCH /api/v1/orgs/{org}/settings`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `registrationEmailPattern` | string | no | Auto-join email regex; empty string clears it. |
| `sessionMaxDurationSeconds` | integer | no | Session max duration override in seconds; <=0 clears the override. |
| `defaultEscalationPolicyUid` | string | no | A UID sets the org default escalation policy (must be a policy in this org); an empty string clears it; omit to leave unchanged. |
| `tracerouteOnFailure` | boolean | no | Sets the organization default for path-trace-on-failure. Omit to leave unchanged. |
| `availabilityExcludeMaintenance` | boolean | no | Sets whether the dashboard availability surfaces leave planned maintenance probes out. Omit to leave unchanged. |
| `reminderIntervalSeconds` | integer | no | Sets the organization default reminder interval: 0 turns reminders off, otherwise 900 to 86400 seconds. Any other value is a 400 `VALIDATION_ERROR` naming the field. Omit to leave unchanged. Example: `3600`. |
| `statusPageAllowedEmbedOrigins` | array of string | no | Replaces the list of origins allowed to frame this organization's public status pages. Each entry must be a scheme and host (`https://intranet.acme.com`, optionally with a port, or a leading `*.` wildcard label such as `https://*.acme.com`); paths, queries, a bare `*`, CSP keywords, whitespace and `;` are refused with a `VALIDATION_ERROR`. An empty array clears the list; omit to leave it unchanged. Takes effect within a minute. |
| `requireTwoFactor` | boolean | no | Turns the organization's two-factor requirement on or off. Turning it on is refused with 409 `TWO_FACTOR_REQUIRED_FOR_ACTOR` when the caller has no second factor themselves, and emails every member who has none. Turning it off is refused with 409 `TWO_FACTOR_ENFORCED_BY_SERVER` while the server-wide switch enforces it. Omit to leave unchanged. |

## Responses

### 200

Updated organization settings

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

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 409

Resource conflict

Body: an `Error` object (`title`, `code`, `detail`).
