# Publish a hand-written incident on a status page

`POST /api/v1/orgs/{org}/status-pages/{statusPageUid}/incidents`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `statusPageUid` | path | string | yes | Status page UID or slug |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `translations` | map of TranslationEntry | no | Hand-written text in other languages, keyed by UI language code (`en`, `fr`, `de`, `es`, `zh`, `pt-BR`, `pt-PT`). The literal `title` / `bodyMarkdown` stay the status page's own language, so the page's language is rejected as a key. An entry is complete or absent: an empty `title` is a VALIDATION_ERROR, and on a status update so is an empty `body` while `bodyMarkdown` is not. A reader in language L sees `translations[L]`, else the recipe (`titleI18n` / `bodyI18n`), else the literal text. Example: `{"fr":{"title":"Panne des paiements","body":"Nous enquêtons."}}`. |
| `title` | string | yes | Customer-facing title. Never paste probe output into it. |
| `state` | string | no | One of: `investigating`, `identified`, `monitoring`, `resolved`. |
| `severity` | string | no | One of: `minor`, `major`, `critical`. |
| `incidentUid` | string (uuid) | no |  |
| `bodyMarkdown` | string | no | Optional first narrative entry. |
| `components` | array of ComponentImpactRequest | no | Affected components and their impact level. A hand-written incident needs no linked incident to name components. |
| `components[].resourceUid` | string (uuid) | yes | A resource of the publication's status page. Any other UID is refused with 422 VALIDATION_ERROR. |
| `components[].impact` | string | yes | Impact level an incident declares on a status page component, worst last. While the incident is open, a declared level replaces the component's live status on the public page and in the page rollup (`degraded_performance` → degraded, `partial_outage` → partial, `major_outage` → down). Uptime numbers never change: they keep reading probe results. `operational` removes the component from the incident. One of: `operational`, `degraded_performance`, `partial_outage`, `major_outage`. |

## Responses

### 201

Publication created

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `translations` | map of TranslationEntry | no | Hand-written text in other languages, keyed by UI language code (`en`, `fr`, `de`, `es`, `zh`, `pt-BR`, `pt-PT`). The literal `title` / `bodyMarkdown` stay the status page's own language, so the page's language is rejected as a key. An entry is complete or absent: an empty `title` is a VALIDATION_ERROR, and on a status update so is an empty `body` while `bodyMarkdown` is not. A reader in language L sees `translations[L]`, else the recipe (`titleI18n` / `bodyI18n`), else the literal text. Example: `{"fr":{"title":"Panne des paiements","body":"Nous enquêtons."}}`. |
| `uid` | string (uuid) | yes |  |
| `statusPageUid` | string (uuid) | yes |  |
| `incidentUid` | string (uuid) | no | The internal incident this publication tracks. Absent for a hand-authored publication, which tracks nothing. |
| `title` | string | yes |  |
| `titleI18n` | LocalizedText | no | Recipe of a sentence the server generated (an incident title, an auto-published status-page entry and its updates): a message key and the values it interpolates, so a client renders the sentence in its reader's language. The literal text next to it stays the fallback for an unknown key. Absent once a person wrote or edited the text. |
| `titleI18n.key` | string | yes | Message key, namespaced by producer: `incident.title.*` (`down`, `downUnnamed`, `degradedFailures`, `degradedFailuresAvailability`, `degradedSlow`, `sloFastBurn`, `sloSlowBurn`) or `publication.*` (status-page templates). Example: `"incident.title.down"`. |
| `titleI18n.params` | object | no | Interpolated values. A `publication.*` recipe without `name` stands for an unnamed component. |
| `titleI18n.params.name` | string | no |  |
| `titleI18n.params.failures` | integer | no |  |
| `titleI18n.params.probes` | integer | no |  |
| `titleI18n.params.slow` | integer | no |  |
| `titleI18n.params.thresholdMs` | integer | no |  |
| `titleI18n.params.availability` | number | no | Percentage, rounded to one decimal. |
| `titleI18n.params.rate` | number | no | SLO burn rate, rounded to one decimal. |
| `state` | string | yes | One of: `investigating`, `identified`, `monitoring`, `resolved`. |
| `severity` | string | no | One of: `minor`, `major`, `critical`. |
| `autoCreated` | boolean | yes | True when the auto-publish pipeline minted it. It gates group CONSOLIDATION only — the automation never appends "also affecting X" notes to a narrative a person wrote. Candidacy for auto-resolve and relapse reopen is decided by `incidentUid` instead: a publication linked to an incident follows the page's `autoResolve` policy whether a machine or a person created it, and one that tracks no incident is never touched by either. |
| `humanTouched` | boolean | yes | True once a person edited the publication or posted an update on it. This flag is the whole basis of the `if_untouched` auto-resolve policy. Publishing an incident onto a page does not set it. |
| `stale` | boolean | no | True when the publication is still open on the public page while the internal incident it tracks has already resolved. Always false for a resolved publication and for a hand-authored one that tracks no incident. |
| `publishedAt` | string (date-time) | yes |  |
| `resolvedAt` | string (date-time) | no |  |
| `createdAt` | string (date-time) | no |  |
| `updatedAt` | string (date-time) | no |  |
| `affectedResources` | array of string | no |  |
| `components` | array of PublicationComponent | no | The affected components and their current impact level, worst first. |
| `components[].resourceUid` | string (uuid) | yes | The status page resource (component). |
| `components[].name` | string | yes | The component's public display name. |
| `components[].impact` | string | yes | Impact level an incident declares on a status page component, worst last. While the incident is open, a declared level replaces the component's live status on the public page and in the page rollup (`degraded_performance` → degraded, `partial_outage` → partial, `major_outage` → down). Uptime numbers never change: they keep reading probe results. `operational` removes the component from the incident. One of: `operational`, `degraded_performance`, `partial_outage`, `major_outage`. |
| `components[].since` | string (date-time) | yes |  |
| `components[].setBy` | string | no | Display name of the user who set the level. Absent when the auto-publish automation set it, or a caller without a user (see setByKind). |
| `components[].setByUid` | string (uuid) | no |  |
| `components[].setByKind` | string | no | Who set the level: a user, or an API token without a user (MCP). Absent only when the auto-publish automation set it; the automation never overwrites a level whose setByKind is set. One of: `user`, `api_token`. |
| `updates` | array of PublicationUpdate | no |  |
| `updates[].translations` | map of TranslationEntry | no | Hand-written text in other languages, keyed by UI language code (`en`, `fr`, `de`, `es`, `zh`, `pt-BR`, `pt-PT`). The literal `title` / `bodyMarkdown` stay the status page's own language, so the page's language is rejected as a key. An entry is complete or absent: an empty `title` is a VALIDATION_ERROR, and on a status update so is an empty `body` while `bodyMarkdown` is not. A reader in language L sees `translations[L]`, else the recipe (`titleI18n` / `bodyI18n`), else the literal text. Example: `{"fr":{"title":"Panne des paiements","body":"Nous enquêtons."}}`. |
| `updates[].uid` | string (uuid) | yes |  |
| `updates[].kind` | string | yes | One of: `investigating`, `identified`, `monitoring`, `resolved`, `maintenance`, `info`. |
| `updates[].title` | string | yes |  |
| `updates[].titleI18n` | LocalizedText | no | Recipe of a sentence the server generated (an incident title, an auto-published status-page entry and its updates): a message key and the values it interpolates, so a client renders the sentence in its reader's language. The literal text next to it stays the fallback for an unknown key. Absent once a person wrote or edited the text. |
| `updates[].titleI18n.key` | string | yes | Message key, namespaced by producer: `incident.title.*` (`down`, `downUnnamed`, `degradedFailures`, `degradedFailuresAvailability`, `degradedSlow`, `sloFastBurn`, `sloSlowBurn`) or `publication.*` (status-page templates). Example: `"incident.title.down"`. |
| `updates[].titleI18n.params` | object | no | Interpolated values. A `publication.*` recipe without `name` stands for an unnamed component. |
| `updates[].titleI18n.params.name` | string | no |  |
| `updates[].titleI18n.params.failures` | integer | no |  |
| `updates[].titleI18n.params.probes` | integer | no |  |
| `updates[].titleI18n.params.slow` | integer | no |  |
| `updates[].titleI18n.params.thresholdMs` | integer | no |  |
| `updates[].titleI18n.params.availability` | number | no | Percentage, rounded to one decimal. |
| `updates[].titleI18n.params.rate` | number | no | SLO burn rate, rounded to one decimal. |
| `updates[].bodyMarkdown` | string | yes |  |
| `updates[].bodyI18n` | LocalizedText | no | Recipe of a sentence the server generated (an incident title, an auto-published status-page entry and its updates): a message key and the values it interpolates, so a client renders the sentence in its reader's language. The literal text next to it stays the fallback for an unknown key. Absent once a person wrote or edited the text. |
| `updates[].bodyI18n.key` | string | yes | Message key, namespaced by producer: `incident.title.*` (`down`, `downUnnamed`, `degradedFailures`, `degradedFailuresAvailability`, `degradedSlow`, `sloFastBurn`, `sloSlowBurn`) or `publication.*` (status-page templates). Example: `"incident.title.down"`. |
| `updates[].bodyI18n.params` | object | no | Interpolated values. A `publication.*` recipe without `name` stands for an unnamed component. |
| `updates[].bodyI18n.params.name` | string | no |  |
| `updates[].bodyI18n.params.failures` | integer | no |  |
| `updates[].bodyI18n.params.probes` | integer | no |  |
| `updates[].bodyI18n.params.slow` | integer | no |  |
| `updates[].bodyI18n.params.thresholdMs` | integer | no |  |
| `updates[].bodyI18n.params.availability` | number | no | Percentage, rounded to one decimal. |
| `updates[].bodyI18n.params.rate` | number | no | SLO burn rate, rounded to one decimal. |
| `updates[].publishedAt` | string (date-time) | yes |  |
| `updates[].authorUid` | string (uuid) | no | Absent for updates generated by the auto-publish pipeline — a machine post has no author, and attributing it to a human would be a lie the UI then renders. |
| `updates[].componentChanges` | array of ComponentChange | no | The component impact changes this update made. |
| `updates[].componentChanges[].resourceUid` | string (uuid) | yes |  |
| `updates[].componentChanges[].name` | string | yes |  |
| `updates[].componentChanges[].from` | string | yes | Impact level an incident declares on a status page component, worst last. While the incident is open, a declared level replaces the component's live status on the public page and in the page rollup (`degraded_performance` → degraded, `partial_outage` → partial, `major_outage` → down). Uptime numbers never change: they keep reading probe results. `operational` removes the component from the incident. One of: `operational`, `degraded_performance`, `partial_outage`, `major_outage`. |
| `updates[].componentChanges[].to` | string | yes | Impact level an incident declares on a status page component, worst last. While the incident is open, a declared level replaces the component's live status on the public page and in the page rollup (`degraded_performance` → degraded, `partial_outage` → partial, `major_outage` → down). Uptime numbers never change: they keep reading probe results. `operational` removes the component from the incident. One of: `operational`, `degraded_performance`, `partial_outage`, `major_outage`. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 409

Resource conflict

Body: an `Error` object (`title`, `code`, `detail`).
