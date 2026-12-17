# Update a status update

`PATCH /api/v1/orgs/{org}/status-updates/{uid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Status update UID |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `translations` | object, nullable | no | Replaces the whole map. `{}` or null clears it. Omit the field to leave it unchanged. Editing the literal text never touches it. |
| `sectionUid` | string (uuid), nullable | no | Set/change the section (must belong to the update's status page), or clear it with null. Omit the field to leave it unchanged; "" is a VALIDATION_ERROR (send null to clear). Clearing sectionUid does not implicitly clear checkUid. |
| `checkUid` | string (uuid), nullable | no | Set/change the check (must be a resource of the update's status page), or clear it with null. Omit the field to leave it unchanged; "" is a VALIDATION_ERROR (send null to clear). Clearing checkUid does not implicitly clear sectionUid. |
| `incidentUid` | string (uuid), nullable | no | Set/change the incident, or clear it with null. Omit the field to leave it unchanged; "" is a VALIDATION_ERROR (send null to clear). |
| `title` | string | no |  |
| `bodyMarkdown` | string | no |  |
| `linkUrl` | string, nullable | no | Set/replace the link URL (must be http/https), or clear it with null or "". Omit the field to leave it unchanged. |
| `kind` | string | no |  |
| `publishedAt` | string (date-time) | no |  |

## Responses

### 200

Status update updated

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `translations` | map of TranslationEntry | no | Hand-written text in other languages, keyed by UI language code (`en`, `fr`, `de`, `es`, `zh`, `pt-BR`, `pt-PT`). The literal `title` / `bodyMarkdown` stay the status page's own language, so the page's language is rejected as a key. An entry is complete or absent: an empty `title` is a VALIDATION_ERROR, and on a status update so is an empty `body` while `bodyMarkdown` is not. A reader in language L sees `translations[L]`, else the recipe (`titleI18n` / `bodyI18n`), else the literal text. Example: `{"fr":{"title":"Panne des paiements","body":"Nous enquêtons."}}`. |
| `uid` | string (uuid) | yes |  |
| `statusPageUid` | string (uuid) | yes |  |
| `sectionUid` | string (uuid) | no |  |
| `checkUid` | string (uuid) | no |  |
| `incidentUid` | string (uuid) | no |  |
| `incidentPublicationUid` | string (uuid) | no | Set when the update is threaded under an incident publication on the status page. Absent for a standalone post (maintenance, info). Assigned by the publication pipeline; ignored on write. |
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
| `linkUrl` | string | no |  |
| `kind` | string | yes | One of: investigating, identified, monitoring, resolved, maintenance, info. |
| `publishedAt` | string (date-time) | yes |  |
| `authorUid` | string | yes |  |
| `createdAt` | string (date-time) | yes |  |
| `updatedAt` | string (date-time) | yes |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
