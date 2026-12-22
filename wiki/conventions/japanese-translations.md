# Japanese translations (ja)

Read when translating a dash0, status0 or server string into Japanese, or when
a Japanese string is reported as wrong. General i18n rules (locale parity, the
identical-value test, the untranslated-JSX lint rule) are in
[dash0-translations.md](dash0-translations.md); this page holds what is
specific to Japanese.

Japanese ships as a single catalog (`ja`). Regional tags (`ja-JP`) and a bare
`ja` all resolve to `ja`.

## Address, tone and typography

- **Register:** polite です/ます form for whole sentences (`保存しました`,
  `〜しています`). Noun labels, headings and buttons use the plain noun form
  with no polite ending: buttons are noun phrases (`保存`, `キャンセル`,
  `削除`, `追加`), never the imperative て form (`保存して`).
- **No sentence case or Title Case concept.** Do not capitalize the first
  letter of Japanese text; Latin brand words keep their own casing.
- **Quotes:** 「」 (corner brackets U+300C / U+300D) for quoted words and
  UI names.
- **Punctuation:** full-width. 。 ends a full sentence; 、 separates list
  items in prose. Never use the ASCII `.` / `,` in Japanese sentences. No
  space after 。 or 、.
- **Dashes:** do **not** use the em dash `—` (U+2014) in server email/notice
  catalogs — repository tests reject it in account, alert, notice and report
  mail. Use a colon, 、 or parentheses instead. Avoid `—` in UI catalogs too.
- **Ellipsis:** one character `…` (or `……` only when the English shows two).
- **Half-width vs full-width Latin/digits:** Latin words, URLs, protocol
  names, numbers and unit symbols stay half-width as the English source
  writes them; kana and kanji take full-width punctuation only.
- **Dates, numbers, units:** never hand-format. Use the `{date}`, `{count}`,
  `{{count}}` placeholders and unit symbols as the English source does. The
  runtime applies Japanese CLDR formatting (comma thousands, dot decimal, no
  space before `%`). Duration units in server catalogs: `{n}日`, `{n}時間`,
  `{n}分`, `{n}秒`, with **no space** between number and unit
  (`1時間5分`, `1日2時間`). Short months are Arabic numerals (`1月`,
  `2月`, …, `12月`); long months are the same `N月` form
  (`common.date.month` reads `{{year}}年{{month}}`).
- **Sentence fragments:** translate the whole sentence; never reorder words
  across placeholders in a way that breaks `{placeholder}` markup.
- **Word order around placeholders:** Japanese is head-last, so a placeholder
  that ends the English sentence may move to the middle. Keep every
  `{{placeholder}}` intact and keep particles attached to the placeholder
  (`{{name}} は`, `{{count}} 件の`) with a half-width space between a Latin
  placeholder and kana/kanji where the English used a space.

## Plurals — dash0 and status0 (i18next) need only `_other`

Every English plural key is stored as `x_one` + `x_other`. In Japanese,
`Intl.PluralRules("ja")` produces **only `other`** — exactly like `zh`. A
Japanese catalog carries **only the `_other` leaf** for every plural base;
never write a `_one` leaf (an extra category fails the parity test, the same
way a redundant zh `_one` does).

| Suffix | Counts | Example for `{{count}} checks` |
|---|---|---|
| `_other` | every count | `{{count}} 件のチェック` |

Rules:

- The `_other` leaf keeps every `{{placeholder}}` of the English value
  (`{{count}}` included, plus any other `{{…}}`); word order may change.
- Do not add plural leaves for keys that are not plural in English.
- If a phrase reads more naturally with a counter (`件`, `個`, `台`), keep the
  `{{count}}` placeholder and attach the counter after it (`{{count}} 件の〜`).

## Plurals — server catalogs (Go) keep TWO leaves

The Go formatter (`i18n.Tn`) only has `_one` and `_other`, and only treats
`n == 1` as one. Japanese never inflects the noun, so for `ja` the two leaves
may carry **identical text** — mirror how the `zh` server catalog does it:

- `_one`: must contain `{count}` (`{count} 件のチェック`).
- `_other`: count-agnostic text; for `ja` the same string is fine
  (`{count} 件のチェック`). A count-agnostic colon label
  (`チェック: {count}`) is also acceptable where it reads better.

Never add `_few`/`_many` leaves to server catalogs — that breaks the Go key
parity / plural pairing tests.

## Incident publication templates (exact — shared by server, dash0 and status0)

These 14 strings must be byte-identical across
`server/internal/handlers/incidentpublications/templates.go` (with `%s` in
place of `{{name}}`), `web/dash0/src/locales/ja/incidents.json`
(`generated.publication`) and `web/status0/src/locales/ja/status.json`
(`publication`).

| Key | Japanese |
|---|---|
| openedTitle | `%s で障害が発生しています` |
| openedBody | `%s に影響する問題を調査しています。` |
| groupOpenedTitle | `一部のサービスで障害が発生しています` |
| resolvedTitle | `%s は復旧しました` |
| resolvedBody | `%s は正常に動作しています。インシデントは解決済みです。` |
| monitoringTitle | `%s は復旧しました` |
| monitoringBody | `影響を受けていたコンポーネントは復旧しました。状況を監視しています。` |
| relapseTitle | `%s で再び障害が発生しています` |
| relapseBody | `%s が再び影響を受けています。調査中です。` |
| alsoAffectingTitle | `このインシデントは %s にも影響しています` |
| alsoAffectingBody | `%s もこのインシデントの影響を受けています。` |
| removedTitle | `%s は監視対象外になりました` |
| removedGenericTitle | `影響を受けていたサービスは監視対象外になりました` |
| removedBody | `監視対象のリソースが削除されました。インシデントは解決済みです。` |

In the dash0/status0 JSON form the `%s` slot is the `{{name}}` placeholder
(`{{name}} で障害が発生しています`), byte-identical otherwise.

## Status and incident labels (exact, reuse everywhere)

| English | Japanese |
|---|---|
| Operational | 正常 |
| Degraded | 性能低下 |
| Partial outage | 一部障害 |
| Outage / Down | 障害 / ダウン |
| System outage | システム障害 |
| Under maintenance | メンテナンス中 |
| Maintenance | メンテナンス |
| Status unknown | 状態不明 |
| All systems operational | すべてのシステムが正常 |
| Some systems degraded | 一部のシステムで性能低下 |
| Warning | 警告 |
| Error | エラー |
| Unknown | 不明 |
| No data | データなし |
| Timeout | タイムアウト |
| Incident state: investigating | 調査中 |
| Incident state: identified | 特定済み |
| Incident state: monitoring | 監視中 |
| Incident state: resolved | 解決済み |
| Incident state: maintenance | メンテナンス |
| Incident state: info | お知らせ |
| Severity: minor / major / critical | 軽微 / 重大 / 深刻 |
| Active incidents | 進行中のインシデント |
| Ongoing maintenance | 実施中のメンテナンス |
| Upcoming maintenance | 予定されたメンテナンス |
| Past maintenance | 過去のメンテナンス |
| Partial System Outage | システムの一部に障害 |
| Scheduled Maintenance | メンテナンス予定 |

## Terminology (use these consistently in all files)

| English | Japanese |
|---|---|
| check | チェック |
| check group | チェックグループ |
| monitoring | 監視 |
| status page | ステータスページ |
| status update | ステータス更新 |
| incident | インシデント |
| alert | アラート |
| outage | 障害 |
| downtime | ダウンタイム |
| uptime / availability | 稼働率 / 可用性 |
| SLO | SLO |
| notification | 通知 |
| notification channel | 通知チャネル |
| notification method | 通知手段 |
| integration | インテグレーション |
| escalation policy | エスカレーションポリシー |
| on-call | オンコール |
| on-call schedule | オンコールスケジュール |
| maintenance window | メンテナンスウィンドウ |
| subscriber | 購読者 |
| dashboard | ダッシュボード |
| region | リージョン |
| private location | プライベートロケーション |
| agent / worker | エージェント / ワーカー |
| passkey | パスキー |
| two-factor authentication | 二要素認証 |
| secret | シークレット |
| credential | 資格情報 |
| token | トークン |
| webhook | Webhook |
| quota | 割り当て |
| entitlement | エンタイトルメント |
| plan | プラン |
| seat | シート |
| snooze | スヌーズ |
| flapping | フラッピング |
| relapse | 再発 |
| confirmation period | 確認期間 |
| recovery period | 復旧期間 |
| fallback | フォールバック |
| impersonation | 代理ログイン |
| request header / response header | リクエストヘッダー / レスポンスヘッダー |
| assertion (check) | アサーション |
| assertion (SAML) | SAML アサーション |
| SMS pumping | SMS ポンピング (SMS pumping) |
| incident publication | インシデントの公開 |
| post-mortem | ポストモーテム |
| acknowledge (incident) | 承認する（インシデント）/ 承認済み |
| sign in / sign out | サインイン / サインアウト |
| organization | 組織 |
| team | チーム |
| member | メンバー |
| viewer | 閲覧者 |
| invitation | 招待 |
| membership request | 参加リクエスト |
| error budget | エラーバジェット |
| burn rate | 消費率 |
| probe | プローブ |
| default region | デフォルトリージョン |

The default-region label `checks:regionLabel.default` is **デフォルト**
(`デフォルト` region badge; `デフォルトリージョン` where the English says
"default region"). Keep this word consistent everywhere.

## What stays in English (identical-allowlist candidates)

Brands, products, protocols and formats are never translated: SolidPing,
HTTP, HTTPS, HTTP/2, HTTP/3, TCP, UDP, ICMP, DNS, TLS, SSL, STARTTLS, MQTT,
WebSocket, PostgreSQL, MySQL, Redis, OAuth, OIDC, SAML, TOTP, LDAP, API, URL,
UID, SID, JSON, YAML, CSV, SVG, PNG, HTML, Markdown, CSS, DNS, Prometheus,
Kubernetes, Docker, Freebox, UptimeRobot, Gatus, Slack, Discord, Telegram,
WhatsApp, GitHub, GitLab, Google, Microsoft, Teams, PagerDuty, Pushover,
Mattermost, Matrix, Zulip, ntfy, Gotify, Twilio, MCP, SLO, SLA, SPF, DKIM,
DMARC, CRAM-MD5, AI, IPv4, IPv6, 2FA, Esc, ms, and channel brand labels.

An entry belongs in the identical allowlist only when the Japanese value is
genuinely identical to the English one, with the reason in the trailing
comment. Never add an allowlist entry to skip a string that has a natural
Japanese equivalent. Note Japanese often appends katakana around a kept Latin
word (`Webhook URL` stays identical; `タイムアウト` does not) — a value that
differs by even one character is not allowlist material.

## Server email tone

Email catalogs (`server/internal/i18n/locales/ja/*.json`) are whole sentences
in an email body, not labels. Keep the tone of a careful operations notice:
complete polite sentences in です/ます form, no abbreviations, no English
sentence structure, no exclamation marks unless the English has one.
Greetings and sign-offs follow the existing locales.

Account email copy is also pinned in
`server/internal/handlers/emailpreview/locale_account_test.go`; subscriber
copy in `server/internal/handlers/statussubscribers/locale_subscriber_test.go`.
When a new language ships, both tables get a `ja` row that matches the catalog
exactly.

## Format notes for the server (format.go)

- `ja` is added to the CLDR `printers` map (`language.Japanese`).
- Two `ja`-only separator branches mirror the `zh` behavior and are approved
  deviations: `Duration` joins major/minor units with **no separator**
  (`1時間5分`, `1日2時間`), and `list()` joins items with **`、`**
  (`a、b と c`), reading the conjunction from `common.list.and` /
  `common.list.or` in the server catalog.
- Numbers: comma thousands, dot decimal, percent sign directly attached
  (`1,234.5`, `99.95%`).
