# List status pages

`GET /api/v1/orgs/{org}/status-pages`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Responses

### 200

List of status pages

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of StatusPage | no |  |
| `data[].uid` | string (uuid) | yes |  |
| `data[].name` | string | yes |  |
| `data[].slug` | string | yes |  |
| `data[].description` | string | no |  |
| `data[].visibility` | string | yes | public = world-readable; private = visible only to signed-in members of the organization (public endpoints answer 404 to everyone else, and always on a custom domain); password = shared with a secret (public endpoints answer 401 STATUS_PAGE_LOCKED until unlocked; signed-in members of the organization skip the unlock). One of: `public`, `private`, `password`. |
| `data[].hasPassword` | boolean | no | Whether an unlock password is stored. The hash itself is never serialized. |
| `data[].hasKioskToken` | boolean | no | Whether a kiosk (TV mode) token is minted for this page. ADMIN payloads only — the public views strip it, and the token itself is returned exactly once, by the POST that mints it. |
| `data[].hideBranding` | boolean | no | On admin payloads: the page's raw white-label opt-in. On the PUBLIC payload: the RESOLVED decision, already ANDed with the org's whiteLabel entitlement. |
| `data[].whiteLabelAllowed` | boolean | no | Whether the org holds the whiteLabel entitlement. Admin payloads only — plan state is never disclosed publicly. |
| `data[].logoUrl` | string | no | Public path of the page's uploaded logo, if any. |
| `data[].faviconUrl` | string | no | Public path of the page's uploaded favicon, if any. |
| `data[].orgName` | string | no | Name of the owning organization. Public view endpoints only. |
| `data[].orgLogoUrl` | string | no | Public `/pub/assets/<file uid>` path of the organization's logo. Omitted when the org has no logo or uses an external URL logo (status0's CSP only allows first-party images). Public view endpoints only. |
| `data[].isDefault` | boolean | yes |  |
| `data[].enabled` | boolean | yes |  |
| `data[].showAvailability` | boolean | yes |  |
| `data[].showResponseTime` | boolean | yes |  |
| `data[].historyDays` | integer | yes | Deprecated, kept in sync with historyPeriod. Always within 1..90. |
| `data[].historyPeriod` | string | yes | History window (24h, 7d, 30d, 90d) |
| `data[].language` | string | no |  |
| `data[].autoPublish` | boolean | no | Whether incidents affecting this page's resources are published automatically as public incidents. FALSE on every page that existed before this feature shipped (the migration deliberately did not opt anyone in retroactively); TRUE by default on pages created since. |
| `data[].autoPublishDelaySeconds` | integer | no | Debounce before an incident becomes public. 0 publishes immediately; an incident that resolves inside this window is never published at all. |
| `data[].publishDegraded` | boolean | no | Whether DEGRADED incidents auto-publish to this page. False everywhere by default: a page that announces outages has not thereby agreed to announce "7 of the last 60 probes failed, currently up". Default: `false`. |
| `data[].refreshIntervalSeconds` | integer | no | How often the public page refreshes itself, in seconds (default 30). 0 turns the automatic refresh off (TV mode keeps polling). Any other value than 0, 15, 30, 60 or 300 is a VALIDATION_ERROR. The page, summary and publications reads send a Cache-Control max-age of the interval, clamped to 15-60 s. |
| `data[].maintenanceUpcomingDays` | integer | no | How many days ahead the public page announces a published maintenance window (default 7). 0 hides the upcoming block. Outside 0-90 is a VALIDATION_ERROR. |
| `data[].maintenancePastDays` | integer | no | How many days back the public page lists a published maintenance window that already ended (default 7). 0 hides the past block. Outside 0-90 is a VALIDATION_ERROR. |
| `data[].autoResolve` | string | no | What an auto-created publication does when its incident resolves. "if_untouched" (the default) resolves it only while nobody has edited it; once a human owns the narrative the automation posts a "component recovered" note and leaves the final resolve to them. One of: `always`, `if_untouched`, `never`. |
| `data[].customCss` | string, nullable | no | Operator-authored CSS the public status page injects as a <style> text node, overriding its CSS custom properties (--brand, --background, --card, --border, the status colors, .dark). Unlike the custom-domain fields this IS returned on the public view — the public renderer is its consumer. Max 64 KB, @import rejected. |
| `data[].customDomain` | string, nullable | no | Customer-owned hostname the page is served on (punycode/ASCII). Present only on the authenticated org endpoints, never on the public view. |
| `data[].customDomainStatus` | string | no | Custom-domain verification state. Authenticated endpoints only. One of: `unverified`, `verified`. |
| `data[].customDomainCertStatus` | string | no | TLS certificate state for the custom domain when the server terminates TLS itself (config acme.enabled). "none" = nothing issued yet (issuance is on-demand, on the first HTTPS request), "issued" = a certificate is in storage, "error" = the last issuance attempt failed (see the server log). Omitted when in-server TLS is disabled or the domain is not verified yet. Authenticated endpoints only. One of: `none`, `issued`, `error`. |
| `data[].customDomainState` | string | no | Custom-domain lifecycle state (spec 2026-08-23-03). "grace" is the one customDomainStatus cannot express: the page is STILL served, but its periodic DNS re-checks are failing and it will stop being served if nothing is done. "demoted" means it already has, and is recoverable — the sweep re-promotes after several consecutive successful checks while a valid certificate is still held. Authenticated endpoints only. One of: `none`, `pending`, `active`, `grace`, `demoted`. |
| `data[].customDomainDegradedSince` | string (date-time), nullable | no | When the domain entered "grace". Absent otherwise. Authenticated endpoints only. |
| `data[].customDomainLastCheck` | string, nullable | no | One-line diagnostic from the last DNS re-check: the verification mode used, the CNAME target expected, what DNS actually returned, and the lookup error if any. Exists so a failing verification is diagnosable from the API instead of by correlating server logs with manual dig runs. Authenticated endpoints only. |
| `data[].customDomainRecords` | array of DnsRecord | no | The DNS records the customer must create. Since v0.8.0 this is exactly ONE entry: the routing CNAME. Its value is the installation CNAME target in "shared" mode, or the page-specific "<token>.cname.<target>" host in "token" mode (server.custom_domain_cname_mode). The TXT ownership challenge was removed. Authenticated endpoints only. |
| `data[].customDomainRecords[].type` | string | yes | DNS record type. Always "CNAME" since v0.8.0. |
| `data[].customDomainRecords[].name` | string | yes | Fully-qualified record name to create. |
| `data[].customDomainRecords[].value` | string | yes | Record value. |
| `data[].settings` | StatusPageSettings | no | Per-page display customization, mirroring the storage shape. An unset section (e.g. availability absent) means "using the default". Present on both admin and public payloads. |
| `data[].settings.availability` | AvailabilitySettings | no | Customizes the green/amber/red availability thresholds rendered on a status page's bars. Omitted fields fall back to the platform defaults (thresholdUp 99.9, thresholdDegraded 99.0). |
| `data[].settings.availability.thresholdUp` | number (double) | no | Green floor — pct >= this renders "up". Default 99.9. |
| `data[].settings.availability.thresholdDegraded` | number (double) | no | Amber floor — pct >= this (and < thresholdUp) renders "degraded"; below it renders "down", subject to the small-bucket calibration guard (a single failed sample never renders down). Default 99.0. |
| `data[].settings.availability.excludeMaintenance` | boolean | no | Leave the probes recorded during an active maintenance window out of the page's availability bars and percentages. A bar that failed only during maintenance, or was measured only during it, renders "maintenance". Default true. |
| `data[].settings.theme` | ThemeSettings | no | Structured theme of a status page, rendered by status0 as CSS variables. |
| `data[].settings.theme.radius` | integer | no | Corner radius in px, both modes. |
| `data[].settings.theme.light` | ThemeTokens | no | Colour overrides of one mode, each a. |
| `data[].settings.theme.light.brand` | string | no |  |
| `data[].settings.theme.light.primary` | string | no |  |
| `data[].settings.theme.light.background` | string | no |  |
| `data[].settings.theme.light.foreground` | string | no |  |
| `data[].settings.theme.light.card` | string | no |  |
| `data[].settings.theme.light.cardForeground` | string | no |  |
| `data[].settings.theme.light.border` | string | no |  |
| `data[].settings.theme.light.statusOk` | string | no |  |
| `data[].settings.theme.light.statusWarning` | string | no |  |
| `data[].settings.theme.light.statusPartial` | string | no | Partial outage color (a declared component impact). |
| `data[].settings.theme.light.statusError` | string | no |  |
| `data[].settings.theme.dark` | ThemeTokens | no | Colour overrides of one mode, each a. |
| `data[].settings.theme.dark.brand` | string | no |  |
| `data[].settings.theme.dark.primary` | string | no |  |
| `data[].settings.theme.dark.background` | string | no |  |
| `data[].settings.theme.dark.foreground` | string | no |  |
| `data[].settings.theme.dark.card` | string | no |  |
| `data[].settings.theme.dark.cardForeground` | string | no |  |
| `data[].settings.theme.dark.border` | string | no |  |
| `data[].settings.theme.dark.statusOk` | string | no |  |
| `data[].settings.theme.dark.statusWarning` | string | no |  |
| `data[].settings.theme.dark.statusPartial` | string | no | Partial outage color (a declared component impact). |
| `data[].settings.theme.dark.statusError` | string | no |  |
| `data[].settings.subscriptions` | SubscriptionsSettings | no | Visitor subscription widget of a status page (email double opt-in and RSS/Atom link). Replaced as a whole on update; null resets it. |
| `data[].settings.subscriptions.hidden` | boolean | no | Hide the widget on the public page. The subscribe endpoints and the feeds keep answering. Default false. |
| `data[].availabilityThresholds` | AvailabilityThresholds | yes | The RESOLVED effective availability thresholds (submitted value, or the platform default when unset) — never null, so consumers never need to know the defaults themselves. |
| `data[].availabilityThresholds.thresholdUp` | number (double) | yes |  |
| `data[].availabilityThresholds.thresholdDegraded` | number (double) | yes |  |
| `data[].sections` | array of StatusPageSection | no |  |
| `data[].sections[].uid` | string (uuid) | yes |  |
| `data[].sections[].name` | string | yes |  |
| `data[].sections[].slug` | string | yes |  |
| `data[].sections[].position` | integer | yes |  |
| `data[].sections[].settings` | StatusPageSectionSettings | no | Display settings of a section, on admin and public payloads. |
| `data[].sections[].settings.columns` | integer | yes | Number of columns the public page lays the section's rows out in. 1 when unset. Phones always show one column. |
| `data[].sections[].settings.collapsedByDefault` | boolean | yes | The public page starts the section closed, unless the section is not fully operational (it then always opens). False when unset. |
| `data[].sections[].status` | string | no | The section's own live status, computed by the server from the same inputs as the page's `overallStatus`. An empty section is `operational`. Public view payloads only. One of: `operational`, `degraded`, `partial`, `down`, `maintenance`, `unknown`. |
| `data[].sections[].statusCounts` | StatusCounts | no | Tallies the page's resources per overallStatus category. |
| `data[].sections[].statusCounts.operational` | integer | yes |  |
| `data[].sections[].statusCounts.degraded` | integer | yes |  |
| `data[].sections[].statusCounts.partial` | integer | yes | Resources an open incident declares in partial outage. |
| `data[].sections[].statusCounts.down` | integer | yes |  |
| `data[].sections[].statusCounts.maintenance` | integer | yes |  |
| `data[].sections[].statusCounts.unknown` | integer | yes |  |
| `data[].sections[].selector` | object | no | The section's dynamic-membership rule, absent on a hand-curated section. Returned on AUTHENTICATED responses only — the public page payload omits it, since a selector spells out the organization's internal label taxonomy. |
| `data[].sections[].selector.all` | boolean | no | Select every non-internal check in the organization. |
| `data[].sections[].selector.labels` | map of string | no | Select checks carrying ALL of these exact key=value labels (AND). Values are exact — there is no existence-only ("*") matching. |
| `data[].sections[].selector.checkGroupUid` | string | no | Select every check in one check group. Accepts the group's UID or slug on input; stored and returned as the canonical UID, scoped to the status page's organization. A group in another organization or a deleted group is rejected with VALIDATION_ERROR. |
| `data[].sections[].selectorMatchTotal` | integer | no | How many checks the selector matches in total. Authenticated responses only. |
| `data[].sections[].selectorTruncated` | boolean | no | True when the match count exceeds the per-section cap (200) and the section is therefore showing a stable alphabetical prefix. Authenticated responses only. |
| `data[].sections[].selectorGroupMissing` | boolean | no | True when a group-based selector (`checkGroupUid`) points to a check group that no longer exists in this organization (deleted). The section's managed resources are removed and the section renders empty until the operator picks another rule. Authenticated responses only. |
| `data[].sections[].resources` | array of StatusPageResource | no |  |
| `data[].sections[].resources[].uid` | string (uuid) | yes |  |
| `data[].sections[].resources[].checkUid` | string (uuid) | no | Set when the resource targets an individual check. |
| `data[].sections[].resources[].checkGroupUid` | string (uuid) | no | Set when the resource targets a check group. |
| `data[].sections[].resources[].selector` | ResourceSelector | no | Membership rule of an aggregate status page component (issue #1273). Exactly one of `labels` (every non-internal check carrying ALL these exact key=value labels) or `checkUids` (checks picked by hand, UIDs or slugs on input, stored as UIDs). Membership is materialized by the server when checks or the page change, never computed while rendering. Above 200 matches, the first 200 by name are members. A check can feed any number of aggregates while staying in one group. Unknown keys are a VALIDATION_ERROR. AUTHENTICATED responses only. |
| `data[].sections[].resources[].selector.labels` | map of string | no | Example: `{"tier":"core"}`. |
| `data[].sections[].resources[].selector.checkUids` | array of string | no |  |
| `data[].sections[].resources[].memberCount` | integer | no | Aggregate only, AUTHENTICATED responses only: how many checks the aggregate currently rolls up. |
| `data[].sections[].resources[].selectorMatchTotal` | integer | no | Aggregate only, AUTHENTICATED responses only: how many checks match the selector before the 200-member cap. |
| `data[].sections[].resources[].selectorTruncated` | boolean | no | Aggregate only, AUTHENTICATED responses only: true when more than 200 checks match, and only the first 200 by name are members. |
| `data[].sections[].resources[].selectorMissingCheckUids` | array of string | no | Aggregate only, AUTHENTICATED responses only: hand-picked checks that no longer exist (deleted). They stay in the stored list and are not members. |
| `data[].sections[].resources[].publicName` | string | no | Display name. Required for an aggregate, which has no check or group name to fall back on. |
| `data[].sections[].resources[].explanation` | string | no |  |
| `data[].sections[].resources[].autoPublish` | boolean, nullable | no | Per-resource auto-publish override. ABSENT/null means "inherit the page setting", which is NOT the same as an explicit false — a page can therefore be flipped on or off without rewriting every resource's intent. |
| `data[].sections[].resources[].managedBySelector` | boolean | no | True when the row was materialized by the section's selector and is owned by it (spec 2026-08-29-11). Deleting it, re-targeting it, writing its `position`, or reordering it away from the arrangement the reconciler maintains all answer `409 CONFLICT` — those edits would be undone on the next reconcile, and a write that reports success and then silently reverts is worse than a refusal. Change the selector instead, or add the check manually (which always wins, and takes over the managed row in place). Its `publicName`, `explanation` and `autoPublish` stay editable — the reconciler never touches them. Manual resources in the same section remain freely deletable and reorderable. Absent means a normal manual resource. AUTHENTICATED responses only — the public payload omits it, because a materialized component renders exactly like a manual one and how it got there is operator context. |
| `data[].sections[].resources[].position` | integer | yes |  |
| `data[].sections[].resources[].impact` | string | no | Impact level an incident declares on a status page component, worst last. While the incident is open, a declared level replaces the component's live status on the public page and in the page rollup (`degraded_performance` → degraded, `partial_outage` → partial, `major_outage` → down). Uptime numbers never change: they keep reading probe results. `operational` removes the component from the incident. One of: `operational`, `degraded_performance`, `partial_outage`, `major_outage`. |
| `data[].sections[].resources[].createdAt` | string (date-time) | no |  |
| `data[].sections[].createdAt` | string (date-time) | no |  |
| `data[].recentUpdates` | array of StatusUpdatePublic | no |  |
| `data[].recentUpdates[].translations` | map of TranslationEntry | no | Hand-written text in other languages, keyed by UI language code (`en`, `fr`, `de`, `es`, `zh`, `pt-BR`, `pt-PT`). The literal `title` / `bodyMarkdown` stay the status page's own language, so the page's language is rejected as a key. An entry is complete or absent: an empty `title` is a VALIDATION_ERROR, and on a status update so is an empty `body` while `bodyMarkdown` is not. A reader in language L sees `translations[L]`, else the recipe (`titleI18n` / `bodyI18n`), else the literal text. Example: `{"fr":{"title":"Panne des paiements","body":"Nous enquêtons."}}`. |
| `data[].recentUpdates[].uid` | string (uuid) | yes |  |
| `data[].recentUpdates[].sectionUid` | string (uuid) | no |  |
| `data[].recentUpdates[].checkUid` | string (uuid) | no |  |
| `data[].recentUpdates[].incidentUid` | string (uuid) | no |  |
| `data[].recentUpdates[].title` | string | yes |  |
| `data[].recentUpdates[].titleI18n` | LocalizedText | no | Recipe of a sentence the server generated (an incident title, an auto-published status-page entry and its updates): a message key and the values it interpolates, so a client renders the sentence in its reader's language. The literal text next to it stays the fallback for an unknown key. Absent once a person wrote or edited the text. |
| `data[].recentUpdates[].titleI18n.key` | string | yes | Message key, namespaced by producer: `incident.title.*` (`down`, `downUnnamed`, `degradedFailures`, `degradedFailuresAvailability`, `degradedSlow`, `sloFastBurn`, `sloSlowBurn`) or `publication.*` (status-page templates). Example: `"incident.title.down"`. |
| `data[].recentUpdates[].titleI18n.params` | object | no | Interpolated values. A `publication.*` recipe without `name` stands for an unnamed component. |
| `data[].recentUpdates[].titleI18n.params.name` | string | no |  |
| `data[].recentUpdates[].titleI18n.params.failures` | integer | no |  |
| `data[].recentUpdates[].titleI18n.params.probes` | integer | no |  |
| `data[].recentUpdates[].titleI18n.params.slow` | integer | no |  |
| `data[].recentUpdates[].titleI18n.params.thresholdMs` | integer | no |  |
| `data[].recentUpdates[].titleI18n.params.availability` | number | no | Percentage, rounded to one decimal. |
| `data[].recentUpdates[].titleI18n.params.rate` | number | no | SLO burn rate, rounded to one decimal. |
| `data[].recentUpdates[].bodyMarkdown` | string | yes |  |
| `data[].recentUpdates[].bodyI18n` | LocalizedText | no | Recipe of a sentence the server generated (an incident title, an auto-published status-page entry and its updates): a message key and the values it interpolates, so a client renders the sentence in its reader's language. The literal text next to it stays the fallback for an unknown key. Absent once a person wrote or edited the text. |
| `data[].recentUpdates[].bodyI18n.key` | string | yes | Message key, namespaced by producer: `incident.title.*` (`down`, `downUnnamed`, `degradedFailures`, `degradedFailuresAvailability`, `degradedSlow`, `sloFastBurn`, `sloSlowBurn`) or `publication.*` (status-page templates). Example: `"incident.title.down"`. |
| `data[].recentUpdates[].bodyI18n.params` | object | no | Interpolated values. A `publication.*` recipe without `name` stands for an unnamed component. |
| `data[].recentUpdates[].bodyI18n.params.name` | string | no |  |
| `data[].recentUpdates[].bodyI18n.params.failures` | integer | no |  |
| `data[].recentUpdates[].bodyI18n.params.probes` | integer | no |  |
| `data[].recentUpdates[].bodyI18n.params.slow` | integer | no |  |
| `data[].recentUpdates[].bodyI18n.params.thresholdMs` | integer | no |  |
| `data[].recentUpdates[].bodyI18n.params.availability` | number | no | Percentage, rounded to one decimal. |
| `data[].recentUpdates[].bodyI18n.params.rate` | number | no | SLO burn rate, rounded to one decimal. |
| `data[].recentUpdates[].linkUrl` | string | no |  |
| `data[].recentUpdates[].kind` | string | yes |  |
| `data[].recentUpdates[].publishedAt` | string (date-time) | yes |  |
| `data[].createdAt` | string (date-time) | no |  |
| `data[].overallStatus` | string | no | Page-level rollup computed server-side from the live status of every resource on the page, so the public views, the summary endpoint, and the SVG badge always agree. Only populated on the live public view paths (GET /api/v1/status-pages/{org} and GET /api/v1/status-pages/{org}/{slug}) — omitted on the authenticated admin listing, which doesn't load live resource data. One of: `operational`, `degraded`, `partial`, `down`, `maintenance`, `unknown`. |
| `data[].statusCounts` | StatusCounts | no | Same population rule as overallStatus. |
| `data[].statusCounts.operational` | integer | yes |  |
| `data[].statusCounts.degraded` | integer | yes |  |
| `data[].statusCounts.partial` | integer | yes | Resources an open incident declares in partial outage. |
| `data[].statusCounts.down` | integer | yes |  |
| `data[].statusCounts.maintenance` | integer | yes |  |
| `data[].statusCounts.unknown` | integer | yes |  |
| `data[].activeIncidents` | array of PublicIncident | no | Currently-open incident publications for this page. Same population rule as overallStatus (public view paths only). Every field on them is operator-authored or templated from the page's own public resource names — probe output, error strings and results.output never reach this payload. |
| `data[].activeIncidents[].translations` | map of TranslationEntry | no | Hand-written text in other languages, keyed by UI language code (`en`, `fr`, `de`, `es`, `zh`, `pt-BR`, `pt-PT`). The literal `title` / `bodyMarkdown` stay the status page's own language, so the page's language is rejected as a key. An entry is complete or absent: an empty `title` is a VALIDATION_ERROR, and on a status update so is an empty `body` while `bodyMarkdown` is not. A reader in language L sees `translations[L]`, else the recipe (`titleI18n` / `bodyI18n`), else the literal text. Example: `{"fr":{"title":"Panne des paiements","body":"Nous enquêtons."}}`. |
| `data[].activeIncidents[].uid` | string (uuid) | yes |  |
| `data[].activeIncidents[].title` | string | yes |  |
| `data[].activeIncidents[].titleI18n` | LocalizedText | no | Recipe of a sentence the server generated (an incident title, an auto-published status-page entry and its updates): a message key and the values it interpolates, so a client renders the sentence in its reader's language. The literal text next to it stays the fallback for an unknown key. Absent once a person wrote or edited the text. |
| `data[].activeIncidents[].titleI18n.key` | string | yes | Message key, namespaced by producer: `incident.title.*` (`down`, `downUnnamed`, `degradedFailures`, `degradedFailuresAvailability`, `degradedSlow`, `sloFastBurn`, `sloSlowBurn`) or `publication.*` (status-page templates). Example: `"incident.title.down"`. |
| `data[].activeIncidents[].titleI18n.params` | object | no | Interpolated values. A `publication.*` recipe without `name` stands for an unnamed component. |
| `data[].activeIncidents[].titleI18n.params.name` | string | no |  |
| `data[].activeIncidents[].titleI18n.params.failures` | integer | no |  |
| `data[].activeIncidents[].titleI18n.params.probes` | integer | no |  |
| `data[].activeIncidents[].titleI18n.params.slow` | integer | no |  |
| `data[].activeIncidents[].titleI18n.params.thresholdMs` | integer | no |  |
| `data[].activeIncidents[].titleI18n.params.availability` | number | no | Percentage, rounded to one decimal. |
| `data[].activeIncidents[].titleI18n.params.rate` | number | no | SLO burn rate, rounded to one decimal. |
| `data[].activeIncidents[].state` | string | yes | One of: `investigating`, `identified`, `monitoring`, `resolved`. |
| `data[].activeIncidents[].severity` | string | no | Display-only public badge. Absent when the operator set none. One of: `minor`, `major`, `critical`. |
| `data[].activeIncidents[].startedAt` | string (date-time) | yes |  |
| `data[].activeIncidents[].resolvedAt` | string (date-time) | no |  |
| `data[].activeIncidents[].affectedResources` | array of string | no | Public display names of the page resources this incident covers. Resolved by walking the PAGE's own resources, so it can only ever contain names the page already renders. |
| `data[].activeIncidents[].components` | array of PublicComponentImpact | no | The affected components and their current impact level, worst first. Empty when the incident declares none. |
| `data[].activeIncidents[].components[].resourceUid` | string (uuid) | yes | The status page resource (component). |
| `data[].activeIncidents[].components[].name` | string | yes | The component's public display name. |
| `data[].activeIncidents[].components[].impact` | string | yes | Impact level an incident declares on a status page component, worst last. While the incident is open, a declared level replaces the component's live status on the public page and in the page rollup (`degraded_performance` → degraded, `partial_outage` → partial, `major_outage` → down). Uptime numbers never change: they keep reading probe results. `operational` removes the component from the incident. One of: `operational`, `degraded_performance`, `partial_outage`, `major_outage`. |
| `data[].activeIncidents[].components[].since` | string (date-time) | yes |  |
| `data[].activeIncidents[].updates` | array of PublicIncidentUpdate | no |  |
| `data[].activeIncidents[].updates[].translations` | map of TranslationEntry | no | Hand-written text in other languages, keyed by UI language code (`en`, `fr`, `de`, `es`, `zh`, `pt-BR`, `pt-PT`). The literal `title` / `bodyMarkdown` stay the status page's own language, so the page's language is rejected as a key. An entry is complete or absent: an empty `title` is a VALIDATION_ERROR, and on a status update so is an empty `body` while `bodyMarkdown` is not. A reader in language L sees `translations[L]`, else the recipe (`titleI18n` / `bodyI18n`), else the literal text. Example: `{"fr":{"title":"Panne des paiements","body":"Nous enquêtons."}}`. |
| `data[].activeIncidents[].updates[].uid` | string (uuid) | yes |  |
| `data[].activeIncidents[].updates[].kind` | string | yes | One of: `investigating`, `identified`, `monitoring`, `resolved`, `maintenance`, `info`. |
| `data[].activeIncidents[].updates[].title` | string | yes |  |
| `data[].activeIncidents[].updates[].titleI18n` | LocalizedText | no | Recipe of a sentence the server generated (an incident title, an auto-published status-page entry and its updates): a message key and the values it interpolates, so a client renders the sentence in its reader's language. The literal text next to it stays the fallback for an unknown key. Absent once a person wrote or edited the text. |
| `data[].activeIncidents[].updates[].titleI18n.key` | string | yes | Message key, namespaced by producer: `incident.title.*` (`down`, `downUnnamed`, `degradedFailures`, `degradedFailuresAvailability`, `degradedSlow`, `sloFastBurn`, `sloSlowBurn`) or `publication.*` (status-page templates). Example: `"incident.title.down"`. |
| `data[].activeIncidents[].updates[].titleI18n.params` | object | no | Interpolated values. A `publication.*` recipe without `name` stands for an unnamed component. |
| `data[].activeIncidents[].updates[].bodyMarkdown` | string | yes |  |
| `data[].activeIncidents[].updates[].bodyI18n` | LocalizedText | no | Recipe of a sentence the server generated (an incident title, an auto-published status-page entry and its updates): a message key and the values it interpolates, so a client renders the sentence in its reader's language. The literal text next to it stays the fallback for an unknown key. Absent once a person wrote or edited the text. |
| `data[].activeIncidents[].updates[].bodyI18n.key` | string | yes | Message key, namespaced by producer: `incident.title.*` (`down`, `downUnnamed`, `degradedFailures`, `degradedFailuresAvailability`, `degradedSlow`, `sloFastBurn`, `sloSlowBurn`) or `publication.*` (status-page templates). Example: `"incident.title.down"`. |
| `data[].activeIncidents[].updates[].bodyI18n.params` | object | no | Interpolated values. A `publication.*` recipe without `name` stands for an unnamed component. |
| `data[].activeIncidents[].updates[].publishedAt` | string (date-time) | yes |  |
| `data[].activeIncidents[].updates[].componentChanges` | array of ComponentChange | no |  |
| `data[].activeIncidents[].updates[].componentChanges[].resourceUid` | string (uuid) | yes |  |
| `data[].activeIncidents[].updates[].componentChanges[].name` | string | yes |  |
| `data[].activeIncidents[].updates[].componentChanges[].from` | string | yes | Impact level an incident declares on a status page component, worst last. While the incident is open, a declared level replaces the component's live status on the public page and in the page rollup (`degraded_performance` → degraded, `partial_outage` → partial, `major_outage` → down). Uptime numbers never change: they keep reading probe results. `operational` removes the component from the incident. One of: `operational`, `degraded_performance`, `partial_outage`, `major_outage`. |
| `data[].activeIncidents[].updates[].componentChanges[].to` | string | yes | Impact level an incident declares on a status page component, worst last. While the incident is open, a declared level replaces the component's live status on the public page and in the page rollup (`degraded_performance` → degraded, `partial_outage` → partial, `major_outage` → down). Uptime numbers never change: they keep reading probe results. `operational` removes the component from the incident. One of: `operational`, `degraded_performance`, `partial_outage`, `major_outage`. |
| `data[].maintenance` | object | no | The page's maintenance blocks, built from the windows published on this page (an operator picks the pages on the window; nothing is guessed from its checks). Public view paths only; absent on the admin payloads. |
| `data[].maintenance.ongoing` | array of PublicMaintenance | yes | Occurrences in progress now (always shown), capped at 10. |
| `data[].maintenance.ongoing[].uid` | string | yes | Maintenance window UID (repeated by a recurring window's occurrences). |
| `data[].maintenance.ongoing[].title` | string | yes |  |
| `data[].maintenance.ongoing[].description` | string | no | Operator-authored plain text (no markdown). Omitted when empty. |
| `data[].maintenance.ongoing[].startsAt` | string (date-time) | yes |  |
| `data[].maintenance.ongoing[].endsAt` | string (date-time) | yes |  |
| `data[].maintenance.ongoing[].active` | boolean | yes | True while the occurrence is in progress. |
| `data[].maintenance.ongoing[].affectedResources` | array of string | yes | Public names of the page's own resources the window targets. A resource the page does not show never appears; may be empty (a window can be published on a page that shows none of its checks). |
| `data[].maintenance.upcoming` | array of PublicMaintenance | yes | Each window's next occurrence starting within maintenanceUpcomingDays, in start order, capped at 10. Empty when the setting is 0. |
| `data[].maintenance.upcoming[].uid` | string | yes | Maintenance window UID (repeated by a recurring window's occurrences). |
| `data[].maintenance.upcoming[].title` | string | yes |  |
| `data[].maintenance.upcoming[].description` | string | no | Operator-authored plain text (no markdown). Omitted when empty. |
| `data[].maintenance.upcoming[].startsAt` | string (date-time) | yes |  |
| `data[].maintenance.upcoming[].endsAt` | string (date-time) | yes |  |
| `data[].maintenance.upcoming[].active` | boolean | yes | True while the occurrence is in progress. |
| `data[].maintenance.upcoming[].affectedResources` | array of string | yes | Public names of the page's own resources the window targets. A resource the page does not show never appears; may be empty (a window can be published on a page that shows none of its checks). |
| `data[].maintenance.past` | array of PublicMaintenance | yes | Each window's last occurrence that ended within maintenancePastDays, most recent first, capped at 10. Empty when the setting is 0. |
| `data[].maintenance.past[].uid` | string | yes | Maintenance window UID (repeated by a recurring window's occurrences). |
| `data[].maintenance.past[].title` | string | yes |  |
| `data[].maintenance.past[].description` | string | no | Operator-authored plain text (no markdown). Omitted when empty. |
| `data[].maintenance.past[].startsAt` | string (date-time) | yes |  |
| `data[].maintenance.past[].endsAt` | string (date-time) | yes |  |
| `data[].maintenance.past[].active` | boolean | yes | True while the occurrence is in progress. |
| `data[].maintenance.past[].affectedResources` | array of string | yes | Public names of the page's own resources the window targets. A resource the page does not show never appears; may be empty (a window can be published on a page that shows none of its checks). |
| `data[].upcomingMaintenance` | array of PublicMaintenance | no | Deprecated: ongoing + upcoming occurrences of `maintenance`, kept for one minor version so a cached old status page bundle keeps working. Absent when there are none. Deprecated. |
| `data[].upcomingMaintenance[].uid` | string | yes | Maintenance window UID (repeated by a recurring window's occurrences). |
| `data[].upcomingMaintenance[].title` | string | yes |  |
| `data[].upcomingMaintenance[].description` | string | no | Operator-authored plain text (no markdown). Omitted when empty. |
| `data[].upcomingMaintenance[].startsAt` | string (date-time) | yes |  |
| `data[].upcomingMaintenance[].endsAt` | string (date-time) | yes |  |
| `data[].upcomingMaintenance[].active` | boolean | yes | True while the occurrence is in progress. |
| `data[].upcomingMaintenance[].affectedResources` | array of string | yes | Public names of the page's own resources the window targets. A resource the page does not show never appears; may be empty (a window can be published on a page that shows none of its checks). |
| `data[].overallAvailabilityPct` | number (double) | no | PAGE-level uptime over the page's own historyPeriod: the arithmetic mean of the per-resource `availability.overallAvailabilityPct` values, with resources that have no data excluded from the mean (never counted as 0 or 100). Omitted when `showAvailability` is false, when no resource has any data, and on the authenticated admin payloads. Public view paths only, like overallStatus. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
