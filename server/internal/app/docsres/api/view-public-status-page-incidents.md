# Public incident history for a status page

`GET /api/v1/status-pages/{org}/{slug}/incidents`

The customer-facing incidents published on this page (spec 2026-08-19-08). Without `active`, returns the page's history window; with `active=true`, only the incidents that are still open — the same set the full page view embeds as `activeIncidents[]`.
Same visibility gate as the full page view: a disabled or non-public page returns 404, identical to a page that doesn't exist. Same caching rule too — Cache-Control: public, max-age=60, stale-while-revalidate=30 for a `public` page, private, no-store for a `password` or `private` one (unlocked or not), since this payload quotes incident titles and update bodies verbatim. No authentication required; a signed-in member of the page's organization (access_token cookie or bearer token, app host only, never a custom domain) also reads its `private` and `password` pages, without unlocking.
Every field is operator-authored or templated from the page's own public resource names. Probe output, error strings and internal hostnames are structurally unable to reach this payload.

## Authentication

None, public endpoint.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `slug` | path | string | yes | Status page slug |
| `active` | query | boolean | no | When "true", returns only incidents that are not resolved. |
| `kiosk` | query | string | no | A page's kiosk (TV mode) token. A valid one grants read-only view of this one page: it bypasses the `password` unlock and makes a `private` page viewable, and the response is served `private, no-store` like an unlocked one. An invalid, revoked or absent token behaves IDENTICALLY — 401 STATUS_PAGE_LOCKED or 404 as the page's visibility dictates — so the parameter is never an oracle for whether a page or a token exists. A disabled page stays 404 regardless. |

## Responses

### 200

The page's public incidents

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of PublicIncident | yes |  |
| `data[].translations` | map of TranslationEntry | no | Hand-written text in other languages, keyed by UI language code (`en`, `fr`, `de`, `es`, `zh`, `pt-BR`, `pt-PT`). The literal `title` / `bodyMarkdown` stay the status page's own language, so the page's language is rejected as a key. An entry is complete or absent: an empty `title` is a VALIDATION_ERROR, and on a status update so is an empty `body` while `bodyMarkdown` is not. A reader in language L sees `translations[L]`, else the recipe (`titleI18n` / `bodyI18n`), else the literal text. Example: `{"fr":{"title":"Panne des paiements","body":"Nous enquêtons."}}`. |
| `data[].uid` | string (uuid) | yes |  |
| `data[].title` | string | yes |  |
| `data[].titleI18n` | LocalizedText | no | Recipe of a sentence the server generated (an incident title, an auto-published status-page entry and its updates): a message key and the values it interpolates, so a client renders the sentence in its reader's language. The literal text next to it stays the fallback for an unknown key. Absent once a person wrote or edited the text. |
| `data[].titleI18n.key` | string | yes | Message key, namespaced by producer: `incident.title.*` (`down`, `downUnnamed`, `degradedFailures`, `degradedFailuresAvailability`, `degradedSlow`, `sloFastBurn`, `sloSlowBurn`) or `publication.*` (status-page templates). Example: `"incident.title.down"`. |
| `data[].titleI18n.params` | object | no | Interpolated values. A `publication.*` recipe without `name` stands for an unnamed component. |
| `data[].titleI18n.params.name` | string | no |  |
| `data[].titleI18n.params.failures` | integer | no |  |
| `data[].titleI18n.params.probes` | integer | no |  |
| `data[].titleI18n.params.slow` | integer | no |  |
| `data[].titleI18n.params.thresholdMs` | integer | no |  |
| `data[].titleI18n.params.availability` | number | no | Percentage, rounded to one decimal. |
| `data[].titleI18n.params.rate` | number | no | SLO burn rate, rounded to one decimal. |
| `data[].state` | string | yes | One of: `investigating`, `identified`, `monitoring`, `resolved`. |
| `data[].severity` | string | no | Display-only public badge. Absent when the operator set none. One of: `minor`, `major`, `critical`. |
| `data[].startedAt` | string (date-time) | yes |  |
| `data[].resolvedAt` | string (date-time) | no |  |
| `data[].affectedResources` | array of string | no | Public display names of the page resources this incident covers. Resolved by walking the PAGE's own resources, so it can only ever contain names the page already renders. |
| `data[].components` | array of PublicComponentImpact | no | The affected components and their current impact level, worst first. Empty when the incident declares none. |
| `data[].components[].resourceUid` | string (uuid) | yes | The status page resource (component). |
| `data[].components[].name` | string | yes | The component's public display name. |
| `data[].components[].impact` | string | yes | Impact level an incident declares on a status page component, worst last. While the incident is open, a declared level replaces the component's live status on the public page and in the page rollup (`degraded_performance` → degraded, `partial_outage` → partial, `major_outage` → down). Uptime numbers never change: they keep reading probe results. `operational` removes the component from the incident. One of: `operational`, `degraded_performance`, `partial_outage`, `major_outage`. |
| `data[].components[].since` | string (date-time) | yes |  |
| `data[].updates` | array of PublicIncidentUpdate | no |  |
| `data[].updates[].translations` | map of TranslationEntry | no | Hand-written text in other languages, keyed by UI language code (`en`, `fr`, `de`, `es`, `zh`, `pt-BR`, `pt-PT`). The literal `title` / `bodyMarkdown` stay the status page's own language, so the page's language is rejected as a key. An entry is complete or absent: an empty `title` is a VALIDATION_ERROR, and on a status update so is an empty `body` while `bodyMarkdown` is not. A reader in language L sees `translations[L]`, else the recipe (`titleI18n` / `bodyI18n`), else the literal text. Example: `{"fr":{"title":"Panne des paiements","body":"Nous enquêtons."}}`. |
| `data[].updates[].uid` | string (uuid) | yes |  |
| `data[].updates[].kind` | string | yes | One of: `investigating`, `identified`, `monitoring`, `resolved`, `maintenance`, `info`. |
| `data[].updates[].title` | string | yes |  |
| `data[].updates[].titleI18n` | LocalizedText | no | Recipe of a sentence the server generated (an incident title, an auto-published status-page entry and its updates): a message key and the values it interpolates, so a client renders the sentence in its reader's language. The literal text next to it stays the fallback for an unknown key. Absent once a person wrote or edited the text. |
| `data[].updates[].titleI18n.key` | string | yes | Message key, namespaced by producer: `incident.title.*` (`down`, `downUnnamed`, `degradedFailures`, `degradedFailuresAvailability`, `degradedSlow`, `sloFastBurn`, `sloSlowBurn`) or `publication.*` (status-page templates). Example: `"incident.title.down"`. |
| `data[].updates[].titleI18n.params` | object | no | Interpolated values. A `publication.*` recipe without `name` stands for an unnamed component. |
| `data[].updates[].titleI18n.params.name` | string | no |  |
| `data[].updates[].titleI18n.params.failures` | integer | no |  |
| `data[].updates[].titleI18n.params.probes` | integer | no |  |
| `data[].updates[].titleI18n.params.slow` | integer | no |  |
| `data[].updates[].titleI18n.params.thresholdMs` | integer | no |  |
| `data[].updates[].titleI18n.params.availability` | number | no | Percentage, rounded to one decimal. |
| `data[].updates[].titleI18n.params.rate` | number | no | SLO burn rate, rounded to one decimal. |
| `data[].updates[].bodyMarkdown` | string | yes |  |
| `data[].updates[].bodyI18n` | LocalizedText | no | Recipe of a sentence the server generated (an incident title, an auto-published status-page entry and its updates): a message key and the values it interpolates, so a client renders the sentence in its reader's language. The literal text next to it stays the fallback for an unknown key. Absent once a person wrote or edited the text. |
| `data[].updates[].bodyI18n.key` | string | yes | Message key, namespaced by producer: `incident.title.*` (`down`, `downUnnamed`, `degradedFailures`, `degradedFailuresAvailability`, `degradedSlow`, `sloFastBurn`, `sloSlowBurn`) or `publication.*` (status-page templates). Example: `"incident.title.down"`. |
| `data[].updates[].bodyI18n.params` | object | no | Interpolated values. A `publication.*` recipe without `name` stands for an unnamed component. |
| `data[].updates[].bodyI18n.params.name` | string | no |  |
| `data[].updates[].bodyI18n.params.failures` | integer | no |  |
| `data[].updates[].bodyI18n.params.probes` | integer | no |  |
| `data[].updates[].bodyI18n.params.slow` | integer | no |  |
| `data[].updates[].bodyI18n.params.thresholdMs` | integer | no |  |
| `data[].updates[].bodyI18n.params.availability` | number | no | Percentage, rounded to one decimal. |
| `data[].updates[].bodyI18n.params.rate` | number | no | SLO burn rate, rounded to one decimal. |
| `data[].updates[].publishedAt` | string (date-time) | yes |  |
| `data[].updates[].componentChanges` | array of ComponentChange | no |  |
| `data[].updates[].componentChanges[].resourceUid` | string (uuid) | yes |  |
| `data[].updates[].componentChanges[].name` | string | yes |  |
| `data[].updates[].componentChanges[].from` | string | yes | Impact level an incident declares on a status page component, worst last. While the incident is open, a declared level replaces the component's live status on the public page and in the page rollup (`degraded_performance` → degraded, `partial_outage` → partial, `major_outage` → down). Uptime numbers never change: they keep reading probe results. `operational` removes the component from the incident. One of: `operational`, `degraded_performance`, `partial_outage`, `major_outage`. |
| `data[].updates[].componentChanges[].to` | string | yes | Impact level an incident declares on a status page component, worst last. While the incident is open, a declared level replaces the component's live status on the public page and in the page rollup (`degraded_performance` → degraded, `partial_outage` → partial, `major_outage` → down). Uptime numbers never change: they keep reading probe results. `operational` removes the component from the incident. One of: `operational`, `degraded_performance`, `partial_outage`, `major_outage`. |

### 401

The status page is password protected and the request carried no valid unlock cookie. The error `code` is `STATUS_PAGE_LOCKED`, deliberately distinct from a generic UNAUTHORIZED: it means "unlock me", not "log in" — public status pages have no accounts. Obtain the cookie from POST /api/v1/status-pages/{org}/{slug}/unlock and replay it.

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
