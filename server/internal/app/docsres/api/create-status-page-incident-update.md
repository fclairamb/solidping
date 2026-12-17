# Append a narrative update to a published incident

`POST /api/v1/orgs/{org}/status-pages/{statusPageUid}/incidents/{uid}/updates`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `statusPageUid` | path | string | yes | Status page UID or slug |
| `uid` | path | string (uuid) | yes | Incident publication UID |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `kind` | string | yes | The first four also advance the publication's state, so the header and the timeline can never disagree. One of: `investigating`, `identified`, `monitoring`, `resolved`, `maintenance`, `info`. |
| `title` | string | no |  |
| `bodyMarkdown` | string | no | Required unless the update changes components. |
| `components` | array of ComponentImpactRequest | no | Impact changes made with this update, in the same transaction. A `resolved` update closes every level instead. |
| `components[].resourceUid` | string (uuid) | yes | A resource of the publication's status page. Any other UID is refused with 422 VALIDATION_ERROR. |
| `components[].impact` | string | yes | Impact level an incident declares on a status page component, worst last. While the incident is open, a declared level replaces the component's live status on the public page and in the page rollup (`degraded_performance` → degraded, `partial_outage` → partial, `major_outage` → down). Uptime numbers never change: they keep reading probe results. `operational` removes the component from the incident. One of: `operational`, `degraded_performance`, `partial_outage`, `major_outage`. |

## Responses

### 201

The appended update

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `translations` | map of TranslationEntry | no | Hand-written text in other languages, keyed by UI language code (`en`, `fr`, `de`, `es`, `zh`, `pt-BR`, `pt-PT`). The literal `title` / `bodyMarkdown` stay the status page's own language, so the page's language is rejected as a key. An entry is complete or absent: an empty `title` is a VALIDATION_ERROR, and on a status update so is an empty `body` while `bodyMarkdown` is not. A reader in language L sees `translations[L]`, else the recipe (`titleI18n` / `bodyI18n`), else the literal text. Example: `{"fr":{"title":"Panne des paiements","body":"Nous enquêtons."}}`. |
| `uid` | string (uuid) | yes |  |
| `kind` | string | yes | One of: `investigating`, `identified`, `monitoring`, `resolved`, `maintenance`, `info`. |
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
| `bodyMarkdown` | string | yes |  |
| `bodyI18n` | LocalizedText | no | Recipe of a sentence the server generated (an incident title, an auto-published status-page entry and its updates): a message key and the values it interpolates, so a client renders the sentence in its reader's language. The literal text next to it stays the fallback for an unknown key. Absent once a person wrote or edited the text. |
| `bodyI18n.key` | string | yes | Message key, namespaced by producer: `incident.title.*` (`down`, `downUnnamed`, `degradedFailures`, `degradedFailuresAvailability`, `degradedSlow`, `sloFastBurn`, `sloSlowBurn`) or `publication.*` (status-page templates). Example: `"incident.title.down"`. |
| `bodyI18n.params` | object | no | Interpolated values. A `publication.*` recipe without `name` stands for an unnamed component. |
| `bodyI18n.params.name` | string | no |  |
| `bodyI18n.params.failures` | integer | no |  |
| `bodyI18n.params.probes` | integer | no |  |
| `bodyI18n.params.slow` | integer | no |  |
| `bodyI18n.params.thresholdMs` | integer | no |  |
| `bodyI18n.params.availability` | number | no | Percentage, rounded to one decimal. |
| `bodyI18n.params.rate` | number | no | SLO burn rate, rounded to one decimal. |
| `publishedAt` | string (date-time) | yes |  |
| `authorUid` | string (uuid) | no | Absent for updates generated by the auto-publish pipeline — a machine post has no author, and attributing it to a human would be a lie the UI then renders. |
| `componentChanges` | array of ComponentChange | no | The component impact changes this update made. |
| `componentChanges[].resourceUid` | string (uuid) | yes |  |
| `componentChanges[].name` | string | yes |  |
| `componentChanges[].from` | string | yes | Impact level an incident declares on a status page component, worst last. While the incident is open, a declared level replaces the component's live status on the public page and in the page rollup (`degraded_performance` → degraded, `partial_outage` → partial, `major_outage` → down). Uptime numbers never change: they keep reading probe results. `operational` removes the component from the incident. One of: `operational`, `degraded_performance`, `partial_outage`, `major_outage`. |
| `componentChanges[].to` | string | yes | Impact level an incident declares on a status page component, worst last. While the incident is open, a declared level replaces the component's live status on the public page and in the page rollup (`degraded_performance` → degraded, `partial_outage` → partial, `major_outage` → down). Uptime numbers never change: they keep reading probe results. `operational` removes the component from the incident. One of: `operational`, `degraded_performance`, `partial_outage`, `major_outage`. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
