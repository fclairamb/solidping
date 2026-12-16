# List status updates

`GET /api/v1/orgs/{org}/status-updates`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `statusPage` | query | string | no | Filter by status page UID |
| `section` | query | string | no | Filter by section UID |
| `check` | query | string | no | Filter by check UID |
| `incident` | query | string | no | Filter by incident UID |
| `limit` | query | integer | no | Maximum results (1-200) |
| `offset` | query | integer | no | Result offset |

## Responses

### 200

List of status updates

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of StatusUpdate | no |  |
| `data[].translations` | map of TranslationEntry | no | Hand-written text in other languages, keyed by UI language code (`en`, `fr`, `de`, `es`, `zh`, `pt-BR`, `pt-PT`). The literal `title` / `bodyMarkdown` stay the status page's own language, so the page's language is rejected as a key. An entry is complete or absent: an empty `title` is a VALIDATION_ERROR, and on a status update so is an empty `body` while `bodyMarkdown` is not. A reader in language L sees `translations[L]`, else the recipe (`titleI18n` / `bodyI18n`), else the literal text. Example: `{"fr":{"title":"Panne des paiements","body":"Nous enquêtons."}}`. |
| `data[].uid` | string (uuid) | yes |  |
| `data[].statusPageUid` | string (uuid) | yes |  |
| `data[].sectionUid` | string (uuid) | no |  |
| `data[].checkUid` | string (uuid) | no |  |
| `data[].incidentUid` | string (uuid) | no |  |
| `data[].incidentPublicationUid` | string (uuid) | no | Set when the update is threaded under an incident publication on the status page. Absent for a standalone post (maintenance, info). Assigned by the publication pipeline; ignored on write. |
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
| `data[].bodyMarkdown` | string | yes |  |
| `data[].bodyI18n` | LocalizedText | no | Recipe of a sentence the server generated (an incident title, an auto-published status-page entry and its updates): a message key and the values it interpolates, so a client renders the sentence in its reader's language. The literal text next to it stays the fallback for an unknown key. Absent once a person wrote or edited the text. |
| `data[].bodyI18n.key` | string | yes | Message key, namespaced by producer: `incident.title.*` (`down`, `downUnnamed`, `degradedFailures`, `degradedFailuresAvailability`, `degradedSlow`, `sloFastBurn`, `sloSlowBurn`) or `publication.*` (status-page templates). Example: `"incident.title.down"`. |
| `data[].bodyI18n.params` | object | no | Interpolated values. A `publication.*` recipe without `name` stands for an unnamed component. |
| `data[].bodyI18n.params.name` | string | no |  |
| `data[].bodyI18n.params.failures` | integer | no |  |
| `data[].bodyI18n.params.probes` | integer | no |  |
| `data[].bodyI18n.params.slow` | integer | no |  |
| `data[].bodyI18n.params.thresholdMs` | integer | no |  |
| `data[].bodyI18n.params.availability` | number | no | Percentage, rounded to one decimal. |
| `data[].bodyI18n.params.rate` | number | no | SLO burn rate, rounded to one decimal. |
| `data[].linkUrl` | string | no |  |
| `data[].kind` | string | yes | One of: investigating, identified, monitoring, resolved, maintenance, info. |
| `data[].publishedAt` | string (date-time) | yes |  |
| `data[].authorUid` | string | yes |  |
| `data[].createdAt` | string (date-time) | yes |  |
| `data[].updatedAt` | string (date-time) | yes |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
