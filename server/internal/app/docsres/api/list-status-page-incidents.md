# List the incident publications on a status page

`GET /api/v1/orgs/{org}/status-pages/{statusPageUid}/incidents`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `statusPageUid` | path | string | yes | Status page UID or slug |
| `state` | query | string | no | One of: `investigating`, `identified`, `monitoring`, `resolved`. |
| `active` | query | boolean | no | When "true", returns only publications that are not resolved. |
| `stale` | query | boolean | no | When "true", returns only publications that are still open on the public page while the internal incident they track has already resolved. Combine with `active=true` for the operator's "needs closing by hand" feed. |
| `limit` | query | integer | no |  |
| `offset` | query | integer | no |  |

## Responses

### 200

List of publications

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of IncidentPublication | yes |  |
| `data[].translations` | map of TranslationEntry | no | Hand-written text in other languages, keyed by UI language code (`en`, `fr`, `de`, `es`, `zh`, `pt-BR`, `pt-PT`). The literal `title` / `bodyMarkdown` stay the status page's own language, so the page's language is rejected as a key. An entry is complete or absent: an empty `title` is a VALIDATION_ERROR, and on a status update so is an empty `body` while `bodyMarkdown` is not. A reader in language L sees `translations[L]`, else the recipe (`titleI18n` / `bodyI18n`), else the literal text. Example: `{"fr":{"title":"Panne des paiements","body":"Nous enquêtons."}}`. |
| `data[].uid` | string (uuid) | yes |  |
| `data[].statusPageUid` | string (uuid) | yes |  |
| `data[].incidentUid` | string (uuid) | no | The internal incident this publication tracks. Absent for a hand-authored publication, which tracks nothing. |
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
| `data[].severity` | string | no | One of: `minor`, `major`, `critical`. |
| `data[].autoCreated` | boolean | yes | True when the auto-publish pipeline minted it. It gates group CONSOLIDATION only — the automation never appends "also affecting X" notes to a narrative a person wrote. Candidacy for auto-resolve and relapse reopen is decided by `incidentUid` instead: a publication linked to an incident follows the page's `autoResolve` policy whether a machine or a person created it, and one that tracks no incident is never touched by either. |
| `data[].humanTouched` | boolean | yes | True once a person edited the publication or posted an update on it. This flag is the whole basis of the `if_untouched` auto-resolve policy. Publishing an incident onto a page does not set it. |
| `data[].stale` | boolean | no | True when the publication is still open on the public page while the internal incident it tracks has already resolved. Always false for a resolved publication and for a hand-authored one that tracks no incident. |
| `data[].publishedAt` | string (date-time) | yes |  |
| `data[].resolvedAt` | string (date-time) | no |  |
| `data[].createdAt` | string (date-time) | no |  |
| `data[].updatedAt` | string (date-time) | no |  |
| `data[].affectedResources` | array of string | no |  |
| `data[].components` | array of PublicationComponent | no | The affected components and their current impact level, worst first. |
| `data[].components[].resourceUid` | string (uuid) | yes | The status page resource (component). |
| `data[].components[].name` | string | yes | The component's public display name. |
| `data[].components[].impact` | string | yes | Impact level an incident declares on a status page component, worst last. While the incident is open, a declared level replaces the component's live status on the public page and in the page rollup (`degraded_performance` → degraded, `partial_outage` → partial, `major_outage` → down). Uptime numbers never change: they keep reading probe results. `operational` removes the component from the incident. One of: `operational`, `degraded_performance`, `partial_outage`, `major_outage`. |
| `data[].components[].since` | string (date-time) | yes |  |
| `data[].components[].setBy` | string | no | Display name of the user who set the level. Absent when the auto-publish automation set it, or a caller without a user (see setByKind). |
| `data[].components[].setByUid` | string (uuid) | no |  |
| `data[].components[].setByKind` | string | no | Who set the level: a user, or an API token without a user (MCP). Absent only when the auto-publish automation set it; the automation never overwrites a level whose setByKind is set. One of: `user`, `api_token`. |
| `data[].updates` | array of PublicationUpdate | no |  |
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
| `data[].updates[].authorUid` | string (uuid) | no | Absent for updates generated by the auto-publish pipeline — a machine post has no author, and attributing it to a human would be a lie the UI then renders. |
| `data[].updates[].componentChanges` | array of ComponentChange | no | The component impact changes this update made. |
| `data[].updates[].componentChanges[].resourceUid` | string (uuid) | yes |  |
| `data[].updates[].componentChanges[].name` | string | yes |  |
| `data[].updates[].componentChanges[].from` | string | yes | Impact level an incident declares on a status page component, worst last. While the incident is open, a declared level replaces the component's live status on the public page and in the page rollup (`degraded_performance` → degraded, `partial_outage` → partial, `major_outage` → down). Uptime numbers never change: they keep reading probe results. `operational` removes the component from the incident. One of: `operational`, `degraded_performance`, `partial_outage`, `major_outage`. |
| `data[].updates[].componentChanges[].to` | string | yes | Impact level an incident declares on a status page component, worst last. While the incident is open, a declared level replaces the component's live status on the public page and in the page rollup (`degraded_performance` → degraded, `partial_outage` → partial, `major_outage` → down). Uptime numbers never change: they keep reading probe results. `operational` removes the component from the incident. One of: `operational`, `degraded_performance`, `partial_outage`, `major_outage`. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
