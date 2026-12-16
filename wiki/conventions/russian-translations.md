# Russian translations (ru)

Read when translating a dash0, status0 or server string into Russian, or when a
Russian string is reported as wrong. General i18n rules (locale parity, the
identical-value test, the untranslated-JSX lint rule) are in
[dash0-translations.md](dash0-translations.md); this page holds what is
specific to Russian.

Russian ships as a single catalog (`ru`). Regional tags (`ru-BY`, `ru-KZ`) and a
bare `ru` all resolve to `ru`.

## Address, tone and typography

- **Register:** neutral, polite «вы» (lowercase, even mid-sentence). No «ты»,
  no colloquialisms. Imperatives in UI controls are infinitive-style
  (`Сохранить`, `Удалить`, `Отмена`);
  in explanatory sentences use the personal form (`вы можете…`, `если вы…`).
- **Sentence case everywhere**, as in `en`: capitalize the first word and
  proper nouns only. Never Title Case.
- **Quotes:** «ёлочки», with inner quotes as „лапки»:
  `«Сохранить»`, `«Статус „Активен“»`.
- **Dashes:** do **not** use the em dash `—` (U+2014) in server email/notice
  catalogs — repository tests reject it in account, alert, notice and report
  mail. Use a colon, comma, parentheses or a plain hyphen `-`. Avoid `—` in
  UI catalogs too; a hyphen or colon is always fine.
- **Ellipsis:** one character `…`.
- **Dates, numbers, units:** never hand-format. Use the `{date}`, `{count}`,
  `{{count}}` placeholders and unit symbols as the English source does. The
  runtime applies Russian CLDR formatting (decimal comma, space thousands
  separator). Units: `{{n}} ms`, `{{n}} s` may be localized as `{{n}} мс`,
  `{{n}} с`, but keep them short and consistent across namespaces.
- **Sentence fragments:** translate the whole sentence; never reorder words
  across placeholders in a way that breaks `{placeholder}` markup.

## Plurals — dash0 and status0 (i18next) need FOUR forms

Every English plural key is stored as `x_one` + `x_other`. In Russian i18next
v27 resolves the plural category through `Intl.PluralRules("ru")`, which
produces **one / few / many / other**. A missing category silently falls back
to English, so a Russian catalog MUST provide all four leaves for every plural
base:

| Suffix | Counts | Example for «{{count}} проверок» |
|---|---|---|
| `_one` | 1, 21, 31, 101… | `{{count}} проверка` |
| `_few` | 2–4, 22–24… | `{{count}} проверки` |
| `_many` | 0, 5–20, 25–30… | `{{count}} проверок` |
| `_other` | fractions (1.5) | `{{count}} проверки` |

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

- `_one`: the singular form (`{count} проверка`) and it must contain `{count}`.
- `_other`: a **count-agnostic** phrasing that reads correctly for *any* count.
  Prefer a colon label that does not decline the noun after the number:
  `Проверок: {count}`, `Активных инцидентов: {count}`. Never put a noun in a
  case that only works for 5+ next to `{count}` (not `{count} проверок`,
  because count 2 would print «2 проверок»).

Never add `_few`/`_many` leaves to server catalogs — that breaks the Go key
parity / plural pairing tests.

## Incident publication templates (exact — shared by server, dash0 and status0)

These 14 strings must be byte-identical across
`server/internal/handlers/incidentpublications/templates.go` (with `%s` in
place of `{{name}}`), `web/dash0/src/locales/ru/incidents.json`
(`generated.publication`) and `web/status0/src/locales/ru/status.json`
(`publication`).

| Key | Russian |
|---|---|
| openedTitle | `{{name}}: возникли проблемы` |
| openedBody | `Мы расследуем проблему, затрагивающую {{name}}.` |
| groupOpenedTitle | `Некоторые сервисы работают с перебоями` |
| resolvedTitle | `{{name}}: работа восстановлена` |
| resolvedBody | `{{name}} снова работает в обычном режиме. Инцидент устранён.` |
| monitoringTitle | `{{name}}: работа восстановлена` |
| monitoringBody | `Затронутый компонент восстановлен. Мы наблюдаем за ситуацией.` |
| relapseTitle | `{{name}}: проблемы возникли снова` |
| relapseBody | `Проблема снова затрагивает {{name}}. Мы расследуем.` |
| alsoAffectingTitle | `Этот инцидент также затрагивает {{name}}` |
| alsoAffectingBody | `Этот инцидент теперь затрагивает и {{name}}.` |
| removedTitle | `{{name}} больше не отслеживается` |
| removedGenericTitle | `Затронутый сервис больше не отслеживается` |
| removedBody | `Отслеживаемый ресурс был удалён. Инцидент устранён.` |

## Status and incident labels (exact, reuse everywhere)

| English | Russian |
|---|---|
| Operational | Работает |
| Degraded | Пониженная производительность |
| Partial outage | Частичный сбой |
| Outage / Down | Сбой / Недоступно |
| System outage | Системный сбой |
| Under maintenance | На обслуживании |
| Maintenance | Обслуживание |
| Status unknown | Статус неизвестен |
| All systems operational | Все системы работают |
| Some systems degraded | Пониженная производительность части систем |
| Warning | Предупреждение |
| Error | Ошибка |
| Unknown | Неизвестно |
| No data | Нет данных |
| Timeout | Тайм-аут |
| Incident state: investigating | Расследуется |
| Incident state: identified | Выявлено |
| Incident state: monitoring | Наблюдение |
| Incident state: resolved | Устранено |
| Incident state: maintenance | Обслуживание |
| Incident state: info | Обновление |
| Severity: minor / major / critical | Незначительный / Существенный / Критический |
| Active incidents | Активные инциденты |
| Uptime | Аптайм |
| Availability | Доступность |

## Terminology (use these consistently in all 35 files)

| English | Russian |
|---|---|
| check (n.) | проверка |
| check group | группа проверок |
| monitoring | мониторинг |
| status page | страница статуса |
| public status | публичный статус |
| incident | инцидент |
| alert | оповещение |
| notification | уведомление |
| notification channel | канал уведомлений |
| escalation policy | политика эскалации |
| paging / page (v.) | оповещение дежурного / оповещать дежурного |
| on-call | дежурство |
| on-call schedule / rotation | график дежурств |
| maintenance window | окно обслуживания |
| scheduled maintenance | плановое обслуживание |
| subscriber | подписчик |
| dashboard | панель управления |
| settings | настройки |
| usage | использование |
| request | запрос |
| response | ответ |
| response time / latency | время отклика / задержка |
| region | регион |
| host | хост |
| target | цель |
| agent | агент |
| worker | воркер |
| private location | приватная локация |
| snooze | отложить уведомления |
| flapping | мигание состояния |
| relapse | повторный сбой |
| fallback | запасной вариант / резервный |
| passkey | ключ доступа (passkey) |
| two-factor authentication | двухфакторная аутентификация |
| session | сессия |
| API token | API-токен |
| personal access token | персональный токен доступа |
| sign in / sign out | войти / выйти |
| sign up / register | зарегистрироваться |
| organization | организация |
| team | команда |
| member | участник |
| viewer | наблюдатель |
| invitation | приглашение |
| membership request | заявка на вступление |
| webhook | вебхук |
| probe | зонд |
| slug | слаг |
| super admin | супер-администратор |
| Major outage (impact) | Существенный сбой |
| browser check | браузерная проверка |
| assertion (JS / SAML) | утверждение |
| error budget | бюджет ошибок |
| burn rate | расходование бюджета |
| fast burn / slow burn | быстрое расходование / медленное расходование |
| impersonation | вход от имени другого пользователя |
| request header / response header | заголовок запроса / заголовок ответа |
| relay / mail relay | релей / почтовый релей |
| incident publication | публикация инцидента |
| severity | критичность |
| acknowledge (incident) | подтвердить |
| acknowledge (UI button) | Подтвердить |
| delete | удалить |
| save | сохранить |
| download | скачать |
| upload | загрузить |
| manage | управлять |
| reset | сбросить |
| search | поиск / искать |
| switch organization | сменить организацию |
| section | раздел |
| file | файл |
| screen | экран |

## What stays in English (identical-allowlist candidates)

Brands, products, protocols and formats are never translated: SolidPing,
HTTP, HTTPS, TCP, UDP, ICMP, DNS, TLS, SSL, MQTT, WebSocket, OAuth, OIDC,
SAML, TOTP, LDAP, API, URL, JSON, YAML, CSV, SVG, PNG, HTML, Markdown, Slack,
Discord, Telegram, WhatsApp, GitHub, GitLab, Google, Microsoft, Teams,
PagerDuty, Pushover, Mattermost, Matrix, Zulip, ntfy, Gotify, MCP, SLO, SLA,
AI, IPv4, IPv6, Esc, and channel brand labels. `Uptime` is translated as
`Аптайм`, `Status` as `Статус`.

An entry belongs in the identical allowlist only when the Russian value is
genuinely identical to the English one, with the reason in the trailing
comment. Never add an allowlist entry to skip a string that has a natural
Russian equivalent.

## Server email tone

Email catalogs (`server/internal/i18n/locales/ru/*.json`) are whole sentences
in an email body, not labels. Keep the tone of a careful operations notice:
complete sentences, polite «вы», no abbreviations (`вы получили`, not `вы
получ.`), no English sentence structure. Greetings and sign-offs follow the
existing locales (no exclamation marks unless the English has one).

Account email copy is also pinned in
`server/internal/handlers/emailpreview/locale_account_test.go`; subscriber
copy in `server/internal/handlers/statussubscribers/locale_subscriber_test.go`.
When a new language ships, both tables get a `ru` row that matches the catalog
exactly.
