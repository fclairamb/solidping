# Ukrainian translations (uk)

Read when translating a dash0, status0 or server string into Ukrainian, or
when a Ukrainian string is reported as wrong. General i18n rules (locale
parity, the identical-value test, the untranslated-JSX lint rule) are in
[dash0-translations.md](dash0-translations.md); this page holds what is
specific to Ukrainian.

Ukrainian ships as a single catalog (`uk`). Regional tags (`uk-UA`) and a bare
`uk` all resolve to `uk`.

## Address, tone and typography

- **Register:** neutral, polite «ви» (lowercase, even mid-sentence). No «ти»,
  no colloquialisms. UI-control imperatives are infinitive-style (`Зберегти`,
  `Видалити`, `Скасувати`); in explanatory sentences use the personal form
  (`ви можете…`, `якщо ви…`).
- **Sentence case everywhere**, as in `en`: capitalize the first word and
  proper nouns only. Never Title Case.
- **Quotes:** «ялинки», with inner quotes as „лапки»: `«Зберегти»`,
  `«Статус „Активен“»`.
- **Dashes:** do **not** use the em dash `—` (U+2014) in server email/notice
  catalogs — repository tests reject it in account, notice and report mail.
  Use a colon, comma, parentheses or a plain hyphen `-`. Avoid `—` in UI
  catalogs too; a hyphen or colon is always fine.
- **Ellipsis:** one character `…`.
- **Apostrophe:** ASCII `'` (U+0027), e.g. `об'єкт`, `з'єднання`.
- **Dates, numbers, units:** never hand-format. Use the `{date}`, `{count}`,
  `{{count}}` placeholders and unit symbols as the English source does. The
  runtime applies Ukrainian CLDR formatting (decimal comma, space thousands
  separator). Server duration units live in `common.duration.*`: `{n} д`,
  `{n} год`, `{n} хв`, `{n} с`. Short months `січ, лют, бер, кві, тра, чер,
  лип, сер, вер, жов, лис, гру`; long months `січень, лютий, березень,
  квітень, травень, червень, липень, серпень, вересень, жовтень, листопад,
  грудень`.
- **Sentence fragments:** translate the whole sentence; never reorder words
  across placeholders in a way that breaks `{placeholder}` markup.

## Plurals — dash0 and status0 (i18next) need FOUR forms

Every English plural key is stored as `x_one` + `x_other`. In Ukrainian
i18next v27 resolves the plural category through `Intl.PluralRules("uk")`,
which produces **one / few / many / other**. A missing category silently falls
back to English, so a Ukrainian catalog MUST provide all four leaves for every
plural base:

| Suffix | Counts | Example for `{{count}} перевірок` |
|---|---|---|
| `_one` | 1, 21, 31, 101… | `{{count}} перевірка` |
| `_few` | 2–4, 22–24… | `{{count}} перевірки` |
| `_many` | 0, 5–20, 25–30… | `{{count}} перевірок` |
| `_other` | fractions (1.5) | `{{count}} перевірки` |

Rules:

- All four leaves keep every `{{placeholder}}` of the English value
  (`{{count}}` included, plus any other `{{…}}`); word order may change.
- The guards also reject a plural base without a category, so never leave a
  `_few`/`_many` out.
- Do not add plural leaves for keys that are not plural in English (no `_few`
  for a plain label).

## Plurals — server catalogs (Go) stay TWO leaves

The Go formatter (`i18n.Tn`) only has `_one` and `_other`, and only treats
`n == 1` as one. Every other count (2, 5, 21…) uses `_other`. Therefore:

- `_one`: the singular form (`{count} перевірка`) and it must contain
  `{count}`.
- `_other`: a **count-agnostic** phrasing that reads correctly for *any* count.
  Prefer a colon label that does not decline the noun after the number:
  `Перевірок: {count}`, `Активних інцидентів: {count}`. Never put a noun in a
  case that only works for 5+ next to `{count}` (not `{count} перевірок`,
  because count 2 would print «2 перевірок»).

Never add `_few`/`_many` leaves to server catalogs — that breaks the Go key
parity / plural pairing tests.

## Incident publication templates (exact — shared by server, dash0 and status0)

These 14 strings must be byte-identical across
`server/internal/handlers/incidentpublications/templates.go` (with `%s` in
place of `{{name}}`), `web/dash0/src/locales/uk/incidents.json`
(`generated.publication`) and `web/status0/src/locales/uk/status.json`
(`publication`).

| Key | Ukrainian |
|---|---|
| openedTitle | `{{name}}: виникли проблеми` |
| openedBody | `Ми розслідуємо проблему, яка впливає на {{name}}.` |
| groupOpenedTitle | `Деякі сервіси працюють з перебоями` |
| resolvedTitle | `{{name}}: роботу відновлено` |
| resolvedBody | `{{name}} знову працює у звичайному режимі. Інцидент вирішено.` |
| monitoringTitle | `{{name}}: роботу відновлено` |
| monitoringBody | `Зачеплений компонент відновлено. Ми спостерігаємо за ситуацією.` |
| relapseTitle | `{{name}}: проблеми виникли знову` |
| relapseBody | `Проблема знову впливає на {{name}}. Ми розслідуємо.` |
| alsoAffectingTitle | `Цей інцидент також впливає на {{name}}` |
| alsoAffectingBody | `Тепер цей інцидент впливає й на {{name}}.` |
| removedTitle | `{{name}} більше не відстежується` |
| removedGenericTitle | `Зачеплений сервіс більше не відстежується` |
| removedBody | `Відстежуваний ресурс було видалено. Інцидент вирішено.` |

## Status and incident labels (exact, reuse everywhere)

| English | Ukrainian |
|---|---|
| Operational | Працює |
| Degraded | Знижена продуктивність |
| Partial outage | Частковий збій |
| Outage / Down | Збій / Недоступно |
| System outage | Системний збій |
| Under maintenance | На обслуговуванні |
| Maintenance | Обслуговування |
| Status unknown | Статус невідомий |
| All systems operational | Усі системи працюють |
| Some systems degraded | Частина систем працює зі зниженою продуктивністю |
| Warning | Попередження |
| Error | Помилка |
| Unknown | Невідомо |
| No data | Немає даних |
| Timeout | Тайм-аут |
| Incident state: investigating | Розслідується |
| Incident state: identified | Виявлено |
| Incident state: monitoring | Спостереження |
| Incident state: resolved | Вирішено |
| Incident state: maintenance | Обслуговування |
| Incident state: info | Оновлення |
| Severity: minor / major / critical | незначний / значний / критичний |
| Active incidents | Активні інциденти |
| Ongoing maintenance | Триває обслуговування |
| Upcoming maintenance | Майбутнє обслуговування |
| Past maintenance | Минуле обслуговування |
| Partial System Outage | Частковий системний збій |
| Scheduled Maintenance | Планове обслуговування |
| Uptime | Аптайм |
| Availability | Доступність |
| Default (region) | За замовчуванням |

## Terminology (use these consistently in all files)

| English | Ukrainian |
|---|---|
| check (n.) | перевірка |
| check group | група перевірок |
| monitoring | моніторинг |
| status page | сторінка статусу |
| public status | публічний статус |
| status update | оновлення статусу |
| incident | інцидент |
| alert | сповіщення |
| notification | повідомлення |
| notification channel | канал сповіщень |
| notification method | спосіб сповіщення |
| escalation policy | політика ескалації |
| paging / page (v.) | оповіщення чергового / сповістити чергового |
| on-call | чергування |
| on-call schedule / rotation | графік чергувань |
| maintenance window | вікно обслуговування |
| scheduled maintenance | планове обслуговування |
| subscriber | підписник |
| dashboard | панель керування |
| settings | налаштування |
| usage | використання |
| request | запит |
| response | відповідь |
| response time / latency | час відповіді / затримка |
| region | регіон |
| host | хост |
| target | ціль |
| agent | агент |
| worker | воркер |
| private location | приватна локація |
| snooze | відкласти сповіщення |
| flapping | мерехтіння стану |
| relapse | повторний збій |
| fallback | резервний варіант / перемкнутися на |
| passkey | ключ доступу (passkey) |
| two-factor authentication | двофакторна автентифікація |
| session | сесія |
| API token | API-токен |
| personal access token | персональний токен доступу |
| sign in / sign out | увійти / вийти |
| sign up / register | зареєструватися |
| organization | організація |
| team | команда |
| member | учасник |
| viewer | спостерігач |
| invitation | запрошення |
| membership request | заявка на вступ |
| webhook | вебхук |
| probe | зонд |
| slug | слаг |
| super admin | суперадміністратор |
| availability | доступність |
| uptime percentage | відсоток аптайму |
| downtime | простій |
| outage | збій / перебій |
| error budget | бюджет помилок |
| burn rate | швидкість витрачання бюджету |
| impersonation | перегляд від імені іншого користувача |
| request header / response header | заголовок запиту / заголовок відповіді |
| relay / mail relay | релей / поштовий релей |
| incident publication | публікація інциденту |
| severity | серйозність |
| acknowledge (incident) | взяти до роботи (підтвердити) |
| assertion (check) | перевірка-твердження |
| assertion (SAML) | твердження SAML |
| SMS pumping | SMS pumping (шахрайство з SMS-трафіком) |
| secret | секрет |
| credential | облікові дані |
| quota | квота |
| entitlement | право (ліміт) |
| plan | тарифний план |
| seat | місце |
| vendor | постачальник |
| integration | інтеграція |
| enabled / disabled | увімкнено / вимкнено |
| widget | віджет |
| post-mortem | розбір інциденту |

## What stays in English (identical-allowlist candidates)

Brands, products, protocols and formats are never translated: SolidPing,
HTTP, HTTPS, TCP, UDP, ICMP, DNS, TLS, SSL, MQTT, WebSocket, OAuth, OIDC,
SAML, TOTP, LDAP, API, URL, JSON, YAML, CSV, SVG, PNG, HTML, Markdown, Slack,
Discord, Telegram, WhatsApp, GitHub, GitLab, Google, Microsoft, Teams,
PagerDuty, Pushover, Mattermost, Matrix, Zulip, ntfy, Gotify, MCP, SLO, SLA,
AI, IPv4, IPv6, Esc, and channel brand labels. `Uptime` → `Аптайм`,
`Status` → `Статус`.

An entry belongs in the identical allowlist only when the Ukrainian value is
genuinely identical to the English one, with the reason in the trailing
comment. Never add an allowlist entry to skip a string that has a natural
Ukrainian equivalent.

## Server email tone

Email catalogs (`server/internal/i18n/locales/uk/*.json`) are whole sentences
in an email body, not labels. Keep the tone of a careful operations notice:
complete sentences, polite «ви», no abbreviations, no English sentence
structure. Greetings and sign-offs follow the existing locales (no exclamation
marks unless the English has one).

Account email copy is also pinned in
`server/internal/handlers/emailpreview/locale_account_test.go`; subscriber
copy in `server/internal/handlers/statussubscribers/locale_subscriber_test.go`.
When a new language ships, both tables get a `uk` row that matches the catalog
exactly.
