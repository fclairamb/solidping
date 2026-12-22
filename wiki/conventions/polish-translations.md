# Polish translations (pl)

Read when translating a dash0, status0 or server string into Polish, or when a
Polish string is reported as wrong. General i18n rules (locale parity, the
identical-value test, the untranslated-JSX lint rule) are in
[dash0-translations.md](dash0-translations.md); this page holds what is
specific to Polish.

Polish ships as a single catalog (`pl`). Regional tags (`pl-PL`) and a bare
`pl` all resolve to `pl`.

## Address, tone and typography

- **Register:** direct everyday UI Polish (`Twoje konto`, `Twoja organizacja`,
  `Możesz…`). Buttons and actions use the imperative (`Zapisz`, `Anuluj`,
  `Usuń`, `Dodaj`).
- **Sentence case everywhere**, as in `en`: capitalize the first word and
  proper nouns only. Never Title Case.
- **Quotes:** „…” (opening U+201E, closing U+201D).
- **Dashes:** do **not** use the em dash `—` (U+2014) in server email/notice
  catalogs — repository tests reject it in account, alert, notice and report
  mail. Use a colon, comma, parentheses or a plain hyphen `-`. Avoid `—` in UI
  catalogs too; a hyphen or colon is always fine.
- **Ellipsis:** one character `…`.
- **Dates, numbers, units:** never hand-format. Use the `{date}`, `{count}`,
  `{{count}}` placeholders and unit symbols as the English source does. The
  runtime applies Polish CLDR formatting (decimal comma, space thousands
  separator). Duration units in server catalogs: `{n} d`, `{n} godz.`,
  `{n} min`, `{n} s`; short months `sty, lut, mar, kwi, maj, cze, lip, sie,
  wrz, paź, lis, gru`, long months nominative (`styczeń`, …, `grudzień`).
- **Sentence fragments:** translate the whole sentence; never reorder words
  across placeholders in a way that breaks `{placeholder}` markup.

## Plurals — dash0 and status0 (i18next) need FOUR forms

Every English plural key is stored as `x_one` + `x_other`. In Polish i18next
v27 resolves the plural category through `Intl.PluralRules("pl")`, which
produces **one / few / many / other**. A missing category silently falls back
to English, so a Polish catalog MUST provide all four leaves for every plural
base:

| Suffix | Counts | Example for `{{count}} kontrol` (check) |
|---|---|---|
| `_one` | 1 | `{{count}} kontrola` |
| `_few` | 2–4, 22–24… | `{{count}} kontrole` |
| `_many` | 0, 5–21, 25–31… | `{{count}} kontroli` |
| `_other` | fractions (1.5) | `{{count}} kontroli` (genitive singular) |

Rules:

- All four leaves keep every `{{placeholder}}` of the English value (`{{count}}`
  included, plus any other `{{…}}`); word order may change.
- The guards also reject a plural base without a category, so never leave a
  `_few`/`_many` out.
- Do not add plural leaves for keys that are not plural in English (no `_few`
  for a plain label).
- `zh` keeps its redundant `_one`; that is fine.

## Plurals — server catalogs (Go) stay TWO leaves

The Go formatter (`i18n.Tn`) only has `_one` and `_other`, and only treats
`n == 1` as one. Every other count (2, 5, 21…) uses `_other`. Therefore:

- `_one`: the singular form (`{count} kontrola`) and it must contain `{count}`.
- `_other`: a **count-agnostic** phrasing that reads correctly for *any* count.
  Prefer a colon label that does not decline the noun after the number:
  `Kontrole: {count}`, `Liczba kontroli: {count}`, `Aktywne incydenty: {count}`.
  Never put a noun in a case that only works for 5+ next to `{count}` (not
  `{count} kontroli`, because count 2 would print „2 kontroli”).

Never add `_few`/`_many` leaves to server catalogs — that breaks the Go key
parity / plural pairing tests.

## Incident publication templates (exact — shared by server, dash0 and status0)

These 14 strings must be byte-identical across
`server/internal/handlers/incidentpublications/templates.go` (with `%s` in
place of `{{name}}`), `web/dash0/src/locales/pl/incidents.json`
(`generated.publication`) and `web/status0/src/locales/pl/status.json`
(`publication`).

| Key | Polish |
|---|---|
| openedTitle | `{{name}}: wystąpiły problemy` |
| openedBody | `Badamy problem dotyczący {{name}}.` |
| groupOpenedTitle | `Niektóre usługi mają problemy` |
| resolvedTitle | `{{name}} znów działa` |
| resolvedBody | `{{name}} znów działa normalnie. Incydent został rozwiązany.` |
| monitoringTitle | `{{name}} znów działa` |
| monitoringBody | `Dotknięty komponent został przywrócony. Monitorujemy sytuację.` |
| relapseTitle | `{{name}}: problemy powróciły` |
| relapseBody | `{{name}} znowu ma problemy. Badamy sprawę.` |
| alsoAffectingTitle | `Ten incydent dotyczy również {{name}}` |
| alsoAffectingBody | `Ten incydent dotyczy teraz również {{name}}.` |
| removedTitle | `{{name}}: monitorowanie zakończone` |
| removedGenericTitle | `Dotknięta usługa nie jest już monitorowana` |
| removedBody | `Monitorowany zasób został usunięty. Incydent został rozwiązany.` |

## Status and incident labels (exact, reuse everywhere)

| English | Polish |
|---|---|
| Operational | Działa |
| Degraded | Ograniczona wydajność |
| Partial outage | Częściowa awaria |
| Outage / Down | Awaria / Niedostępny |
| System outage | Awaria systemu |
| Under maintenance | W trakcie konserwacji |
| Maintenance | Konserwacja |
| Status unknown | Status nieznany |
| All systems operational | Wszystkie systemy działają |
| Some systems degraded | Część systemów działa z ograniczoną wydajnością |
| Warning | Ostrzeżenie |
| Error | Błąd |
| Unknown | Nieznany |
| No data | Brak danych |
| Timeout | Przekroczenie limitu czasu |
| Incident state: investigating | Analizowanie |
| Incident state: identified | Zidentyfikowano |
| Incident state: monitoring | Monitorowanie |
| Incident state: resolved | Rozwiązano |
| Incident state: maintenance | Konserwacja |
| Incident state: info | Aktualizacja |
| Severity: minor / major / critical | drobny / poważny / krytyczny |
| Active incidents | Aktywne incydenty |
| Ongoing maintenance | Trwająca konserwacja |
| Upcoming maintenance | Nadchodząca konserwacja |
| Past maintenance | Miniona konserwacja |
| Partial System Outage | Częściowa awaria systemu |
| Scheduled Maintenance | Zaplanowana konserwacja |

## Terminology (use these consistently in all files)

| English | Polish |
|---|---|
| check (n.) | kontrola |
| check group | grupa kontroli |
| monitoring | monitorowanie |
| status page | strona statusu |
| status update | aktualizacja statusu |
| incident | incydent |
| alert | alert |
| paging / alert notifications | powiadamianie alarmowe / powiadomienia alarmowe |
| notification | powiadomienie |
| notification channel | kanał powiadomień |
| notification method | metoda powiadomień |
| escalation policy | polityka eskalacji |
| on-call | dyżur |
| on-call schedule | harmonogram dyżurów |
| maintenance window | okno serwisowe |
| subscriber | subskrybent |
| dashboard | panel |
| availability | dostępność |
| uptime percentage | wskaźnik dostępności |
| widget | widżet |
| two-factor authentication | uwierzytelnianie dwuskładnikowe |
| passkey | klucz dostępu (passkey) |
| secret | sekret |
| credential | poświadczenie |
| quota | limit |
| entitlement | uprawnienie |
| plan | plan |
| seat | miejsce |
| vendor | dostawca |
| snooze | wstrzymanie powiadomień / wstrzymaj |
| flapping | migotanie |
| relapse | nawrót |
| confirmation / recovery period | okres potwierdzenia / okres przywrócenia |
| fallback | rozwiązanie zapasowe / przełączyć na |
| impersonation | impersonacja |
| request header / response header | nagłówek żądania / nagłówek odpowiedzi |
| assertion (check) | asercja |
| assertion (SAML) | asercja SAML |
| SMS pumping | pompowanie SMS (SMS pumping) |
| region | region |
| agent / worker | agent / worker |
| private location | lokalizacja prywatna |
| incident publication | publikacja incydentu |
| post-mortem | analiza powypadkowa |
| acknowledge (incident) | potwierdzić (incydent); potwierdzony |
| sign in / sign out | zaloguj się / wyloguj się |
| organization | organizacja |
| team | zespół |
| member | członek |
| viewer | obserwator |
| invitation | zaproszenie |
| membership request | prośba o dołączenie |
| webhook | webhook |
| error budget | budżet błędów |
| burn rate | tempo zużycia |
| probe | próbka / sonda |

## What stays in English (identical-allowlist candidates)

Brands, products, protocols and formats are never translated: SolidPing,
HTTP, HTTPS, TCP, UDP, ICMP, DNS, TLS, SSL, MQTT, WebSocket, OAuth, OIDC,
SAML, TOTP, LDAP, API, URL, JSON, YAML, CSV, SVG, PNG, HTML, Markdown, Slack,
Discord, Telegram, WhatsApp, GitHub, GitLab, Google, Microsoft, Teams,
PagerDuty, Pushover, Mattermost, Matrix, Zulip, ntfy, Gotify, MCP, SLO, SLA,
AI, IPv4, IPv6, Esc, and channel brand labels.

An entry belongs in the identical allowlist only when the Polish value is
genuinely identical to the English one, with the reason in the trailing
comment. Never add an allowlist entry to skip a string that has a natural
Polish equivalent.

## Server email tone

Email catalogs (`server/internal/i18n/locales/pl/*.json`) are whole sentences
in an email body, not labels. Keep the tone of a careful operations notice:
complete sentences, direct `Twoje…` address, no abbreviations, no English
sentence structure. Greetings and sign-offs follow the existing locales (no
exclamation marks unless the English has one).

Account email copy is also pinned in
`server/internal/handlers/emailpreview/locale_account_test.go`; subscriber
copy in `server/internal/handlers/statussubscribers/locale_subscriber_test.go`.
When a new language ships, both tables get a `pl` row that matches the catalog
exactly.
