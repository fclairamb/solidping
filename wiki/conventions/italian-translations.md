# Italian translations (it)

Read when translating a dash0, status0 or server string into Italian, or when an
Italian string is reported as wrong. General i18n rules (locale parity, the
identical-value test, the untranslated-JSX lint rule) are in
[dash0-translations.md](dash0-translations.md); this page holds what is
specific to Italian.

Italian ships as a single catalog (`it`). Regional tags (`it-IT`) and a bare
`it` all resolve to `it`.

## Address, tone and typography

- **Register:** informal second-person singular **"tu"**, the modern SaaS
  standard (Google, Slack, GitHub all use "tu"), consistent with the informal
  register of `fr`/`de`/`es` already in the repository. Sentences address the
  reader directly (`Il tuo account`, `La tua organizzazione`, `Puoi…`).
- **Buttons and actions** use the second-person singular **imperative**:
  `Salva`, `Annulla`, `Elimina`, `Aggiungi`. Standalone labels may be nouns
  where English uses nouns.
- **Sentence case everywhere**, as in `en`: capitalize the first word and
  proper nouns only. Never Title Case.
- **Quotes:** «» (guillemets, preferred) or “” (U+201C/U+201D); never straight
  quotes around translated prose.
- **Dashes:** do **not** use the em dash `—` (U+2014) in server email/notice
  catalogs — repository tests reject it in account, alert, notice and report
  mail. Use a colon, comma, parentheses or a plain hyphen `-`. Avoid `—` in UI
  catalogs too; a hyphen or colon is always fine.
- **Ellipsis:** one character `…`.
- **Dates, numbers, units:** never hand-format. Use the `{date}`, `{count}`,
  `{{count}}` placeholders and unit symbols as the English source does. The
  runtime applies Italian CLDR formatting (decimal comma, dot thousands
  separator, `dd/mm/yyyy` dates). Duration units in server catalogs:
  `{n} g`, `{n} h`, `{n} min`, `{n} s`; short months `gen, feb, mar, apr, mag,
  giu, lug, ago, set, ott, nov, dic`, long months `gennaio, febbraio, marzo,
  aprile, maggio, giugno, luglio, agosto, settembre, ottobre, novembre,
  dicembre`.
- **Sentence fragments:** translate the whole sentence; never reorder words
  across placeholders in a way that breaks `{placeholder}` markup.
- **Apostrophes:** Italian elision uses the typographic apostrophe `’`
  (`l’incidente`, `un’avvisaglia`); the repository catalogs use the ASCII
  apostrophe `'` exactly as the `fr` catalogs do — follow the existing files.

## Plurals — dash0 and status0 (i18next) need TWO forms

Every English plural key is stored as `x_one` + `x_other`. In Italian i18next
resolves the plural category through `Intl.PluralRules("it")`, which produces
**one / many / other**, but for realistic counts (0–201, 0.5) only **one** and
**other** are ever selected. An Italian catalog therefore provides exactly
`_one` + `_other` for every plural base:

| Suffix | Counts | Example for `{{count}} controlli` (check) |
|---|---|---|
| `_one` | 1 | `{{count}} controllo` |
| `_other` | 0, 2–21, fractions | `{{count}} controlli` |

Rules:

- Do **not** write `_many` or `_few` leaves — they are never selected and
  break the parity checks.
- Both leaves keep every `{{placeholder}}` of the English value (`{{count}}`
  included, plus any other `{{…}}`); word order may change.
- Do not add plural leaves for keys that are not plural in English (no `_one`
  for a plain label).

## Plurals — server catalogs (Go) stay TWO leaves

The Go formatter (`i18n.Tn`) only has `_one` and `_other`, and only treats
`n == 1` as one. Every other count (0, 2, 5, 21…) uses `_other`. Therefore:

- `_one`: the singular form (`{count} controllo`) and it must contain
  `{count}`.
- `_other`: a **count-agnostic** phrasing that reads correctly for *any*
  count. Prefer a colon label that does not inflect the noun after the number:
  `Controlli: {count}`, `Numero di controlli: {count}`, `Incidenti attivi:
  {count}`. Never put a noun next to `{count}` in a form that only works for
  one number (`{count} controlli` fails for 1 if it ever reaches `_other`).

Never add `_few`/`_many` leaves to server catalogs — that breaks the Go key
parity / plural pairing tests.

## Incident publication templates (exact — shared by server, dash0 and status0)

These 14 strings must be byte-identical across
`server/internal/handlers/incidentpublications/templates.go` (with `%s` in
place of `{{name}}`), `web/dash0/src/locales/it/incidents.json`
(`generated.publication`) and `web/status0/src/locales/it/status.json`
(`publication`).

| Key | Italian |
|---|---|
| openedTitle | `{{name}} sta riscontrando problemi` |
| openedBody | `Stiamo indagando su un problema che riguarda {{name}}.` |
| groupOpenedTitle | `Alcuni servizi riscontrano problemi` |
| resolvedTitle | `{{name}} funziona di nuovo` |
| resolvedBody | `{{name}} funziona di nuovo regolarmente. L'incidente è stato risolto.` |
| monitoringTitle | `{{name}} funziona di nuovo` |
| monitoringBody | `Il componente interessato è stato ripristinato. Stiamo monitorando la situazione.` |
| relapseTitle | `{{name}} presenta di nuovo problemi` |
| relapseBody | `{{name}} è di nuovo interessato. Stiamo indagando.` |
| alsoAffectingTitle | `Questo incidente riguarda anche {{name}}` |
| alsoAffectingBody | `{{name}} è ora interessato anche da questo incidente.` |
| removedTitle | `{{name}} non è più monitorato` |
| removedGenericTitle | `Il servizio interessato non è più monitorato` |
| removedBody | `La risorsa monitorata è stata rimossa. L'incidente è stato risolto.` |

## Status and incident labels (exact, reuse everywhere)

| English | Italian |
|---|---|
| Operational | Operativo |
| Degraded | Prestazioni degradate |
| Partial outage | Interruzione parziale |
| Outage / Down | Interruzione / Non disponibile |
| System outage | Interruzione del sistema |
| Under maintenance | In manutenzione |
| Maintenance | Manutenzione |
| Status unknown | Stato sconosciuto |
| All systems operational | Tutti i sistemi sono operativi |
| Some systems degraded | Alcuni sistemi hanno prestazioni degradate |
| Warning | Avviso |
| Error | Errore |
| Unknown | Sconosciuto |
| No data | Nessun dato |
| Timeout | Timeout |
| Incident state: investigating | Indagine in corso |
| Incident state: identified | Identificato |
| Incident state: monitoring | Monitoraggio |
| Incident state: resolved | Risolto |
| Incident state: maintenance | Manutenzione |
| Incident state: info | Aggiornamento |
| Severity: minor / major / critical | minore / grave / critico |
| Active incidents | Incidenti attivi |
| Ongoing maintenance | Manutenzione in corso |
| Upcoming maintenance | Manutenzione pianificata |
| Past maintenance | Manutenzione passata |
| Partial System Outage | Interruzione parziale del sistema |
| Scheduled Maintenance | Manutenzione pianificata |

## Terminology (use these consistently in all files)

| English | Italian |
|---|---|
| check (n.) | controllo |
| check group | gruppo di controlli |
| monitoring | monitoraggio |
| status page | pagina di stato |
| status update | aggiornamento di stato |
| incident | incidente |
| alert | avviso |
| notification | notifica |
| notification channel | canale di notifica |
| notification method | metodo di notifica |
| escalation policy | criterio di escalation (anche: politica di escalation) |
| on-call | reperibilità |
| on-call schedule | pianificazione della reperibilità |
| maintenance window | finestra di manutenzione |
| integration | integrazione |
| subscriber | iscritto |
| dashboard | cruscotto |
| availability | disponibilità |
| uptime / downtime | disponibilità / tempo di fermo |
| outage | interruzione / disservizio |
| widget | widget |
| two-factor authentication | autenticazione a due fattori |
| passkey | chiave d'accesso |
| secret | segreto |
| credential | credenziale |
| quota | quota |
| entitlement | diritto |
| plan | piano |
| seat | posto (licenza utente) |
| vendor | fornitore |
| snooze | rinvio / rinviare |
| flapping | flapping (instabilità di stato) |
| relapse | recidiva |
| confirmation / recovery period | periodo di conferma / periodo di ripristino |
| fallback | soluzione di fallback / passare al fallback |
| impersonation | impersonazione |
| request header / response header | header della richiesta / header della risposta |
| assertion (check) | asserzione |
| assertion (SAML) | asserzione SAML |
| SMS pumping | SMS pumping |
| region | regione |
| agent / worker | agente / worker |
| private location | posizione privata |
| incident publication | pubblicazione dell'incidente |
| post-mortem | analisi post-incidente |
| acknowledge (incident) | prendere in carico (incidente); preso in carico |
| sign in / sign out | accedi / esci |
| organization | organizzazione |
| team | team |
| member | membro |
| viewer | osservatore |
| invitation | invito |
| membership request | richiesta di adesione |
| webhook | webhook |
| error budget | budget di errore |
| burn rate | tasso di consumo |
| probe | sonda |

## What stays in English (identical-allowlist candidates)

Brands, products, protocols and formats are never translated: SolidPing,
HTTP, HTTPS, TCP, UDP, ICMP, DNS, TLS, SSL, MQTT, WebSocket, OAuth, OIDC,
SAML, TOTP, LDAP, API, URL, JSON, YAML, CSV, SVG, PNG, HTML, Markdown, Slack,
Discord, Telegram, WhatsApp, GitHub, GitLab, Google, Microsoft, Teams,
PagerDuty, Pushover, Mattermost, Matrix, Zulip, ntfy, Gotify, MCP, SLO, SLA,
AI, IPv4, IPv6, Esc, and channel brand labels. Also left untranslated where
English uses them as technical terms: timeout, webhook, token, worker,
heartbeat, log, cache, rate limit.

An entry belongs in the identical allowlist only when the Italian value is
genuinely identical to the English one, with the reason in the trailing
comment. Never add an allowlist entry to skip a string that has a natural
Italian equivalent.

## Server email tone

Email catalogs (`server/internal/i18n/locales/it/*.json`) are whole sentences
in an email body, not labels. Keep the tone of a careful operations notice:
complete sentences, direct `tu` address (`Il tuo…`, `Puoi…`), no
abbreviations, no English sentence structure. Greetings and sign-offs follow
the existing locales (no exclamation marks unless the English has one).

Account email copy is also pinned in
`server/internal/handlers/emailpreview/locale_account_test.go`; subscriber
copy in `server/internal/handlers/statussubscribers/locale_subscriber_test.go`.
When a new language ships, both tables get an `it` row that matches the
catalog exactly.
