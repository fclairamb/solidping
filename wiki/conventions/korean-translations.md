# Korean translations (ko)

Read when translating a dash0, status0 or server string into Korean, or when a
Korean string is reported as wrong. General i18n rules (locale parity, the
identical-value test, the untranslated-JSX lint rule) are in
[dash0-translations.md](dash0-translations.md); this page holds what is
specific to Korean.

Korean ships as a single catalog (`ko`). Regional tags (`ko-KR`) and a bare
`ko` all resolve to `ko`.

## Register, tone and typography

- **Register:** 합니다체 (formal polite) for whole sentences: `~합니다`,
  `~입니다`. Example: `계정 설정을 저장했습니다`, `문제를 조사하고 있습니다`.
  Standalone labels, headings and table cells are noun phrases, not sentences:
  `계정`, `조직`, `모니터링`.
- **Buttons and actions use the noun form**, not the imperative: `저장` (save),
  `취소` (cancel), `삭제` (delete), `추가` (add). Full-sentence action copy
  (`~하시겠습니까?`) stays a question in 합니다체.
- **Punctuation:** standard Korean punctuation. The full stop `。` and the
  comma `，` are never used; Korean uses the same `.` and `,` as English, plus
  `·` as the label separator where English uses `·`. Question sentences end
  with `?`; exclamations only when the English has one.
- **Dashes:** do **not** use the em dash `—` (U+2014) in server email/notice
  catalogs — repository tests reject it in account, alert, notice and report
  mail. Use a colon, comma, parentheses or a plain hyphen `-`. Avoid `—` in UI
  catalogs too; a hyphen or colon is always fine.
- **Ellipsis:** one character `…`.
- **Spaces:** Korean inserts a space between a particle-free word boundary
  where English has one (`7월 5일`, `1일 2시간`). Never hand-format dates,
  numbers or units: use the `{date}`, `{count}`, `{{count}}` placeholders and
  unit symbols as the English source does. The runtime applies Korean CLDR
  formatting (comma thousands separator, dot decimal separator, percent sign
  with no space: `1,234.5`, `99.95%`).
- **Sentence fragments:** translate the whole sentence; never reorder words
  across placeholders in a way that breaks `{placeholder}` markup.

## Plurals — dash0 and status0 (i18next) need ONLY `_other`

`Intl.PluralRules("ko")` produces only the **other** category, like `zh`.
Every English plural key is stored as `x_one` + `x_other`, but a Korean catalog
carries only the `_other` leaf for every plural base. Do **not** ship a `_one`
leaf: an extra category fails the parity tests (the same failure a zh `_one`
would produce), and `scripts/i18n-normalize.mjs` would strip it again.

| Suffix | Example for `{{count}} checks` |
|---|---|
| `_other` | `{{count}}개의 체크` |

Rules:

- The single `_other` leaf keeps every `{{placeholder}}` of the English value
  (`{{count}}` included, plus any other `{{…}}`); word order may change.
- Do not add plural leaves for keys that are not plural in English.

## Plurals — server catalogs (Go) stay TWO leaves

The Go formatter (`i18n.Tn`) only has `_one` and `_other`, so Korean server
catalogs keep both leaves even though the text is identical (Korean does not
inflect for count):

- `_one`: must contain `{count}` (Go key parity requires it), e.g.
  `{count}개의 활성 인시던트`.
- `_other`: a **count-agnostic** phrasing that reads correctly for *any*
  count. Prefer a colon label that does not couple the noun to the number:
  `활성 인시던트: {count}`. Never write a form that only works next to one
  count (not `인시던트 {count}건` for `_one` while `_other` differs).

Never add `_few`/`_many`/`_zero` leaves to server catalogs — that breaks the
Go key parity / plural pairing tests.

## Incident publication templates (exact — shared by server, dash0 and status0)

These 14 strings must be byte-identical across
`server/internal/handlers/incidentpublications/templates.go` (with `%s` in
place of `{{name}}`), `web/dash0/src/locales/ko/incidents.json`
(`generated.publication`) and `web/status0/src/locales/ko/status.json`
(`publication`). Copy them verbatim from this table; do not re-translate.

| Key | Korean |
|---|---|
| openedTitle | `{{name}}: 문제가 발생했습니다` |
| openedBody | `{{name}}에 영향을 주는 문제를 조사하고 있습니다.` |
| groupOpenedTitle | `일부 서비스에 문제가 발생했습니다` |
| resolvedTitle | `{{name}}이(가) 복구되었습니다` |
| resolvedBody | `{{name}}이(가) 정상 운영으로 복구되었습니다. 인시던트가 해결되었습니다.` |
| monitoringTitle | `{{name}}이(가) 복구되었습니다` |
| monitoringBody | `영향을 받은 구성 요소가 복구되었습니다. 상황을 모니터링하고 있습니다.` |
| relapseTitle | `{{name}}: 문제가 재발했습니다` |
| relapseBody | `{{name}}이(가) 다시 영향을 받고 있습니다. 조사 중입니다.` |
| alsoAffectingTitle | `이 인시던트는 {{name}}에도 영향을 줍니다` |
| alsoAffectingBody | `이제 이 인시던트는 {{name}}에도 영향을 줍니다.` |
| removedTitle | `{{name}}: 모니터링 종료` |
| removedGenericTitle | `영향을 받은 서비스가 더 이상 모니터링되지 않습니다` |
| removedBody | `모니터링되던 리소스가 제거되었습니다. 인시던트가 해결되었습니다.` |

The `이(가)` particle is the standard convention for a name whose final
syllable's vowel cannot be known; keep it exactly as written above. Where the
name slot is replaced by a generic phrase (`groupOpenedTitle` standing in for
the name), the sentence must still read naturally.

## Status and incident labels (exact, reuse everywhere)

| English | Korean |
|---|---|
| Operational | 정상 |
| Degraded | 성능 저하 |
| Partial outage | 부분 장애 |
| Outage / Down | 장애 / 다운 |
| System outage | 시스템 장애 |
| Under maintenance | 유지보수 중 |
| Maintenance | 유지보수 |
| Status unknown | 상태 미확인 |
| All systems operational | 모든 시스템 정상 |
| Some systems degraded | 일부 시스템 성능 저하 |
| Warning | 경고 |
| Error | 오류 |
| Unknown | 알 수 없음 |
| No data | 데이터 없음 |
| Timeout | 시간 초과 |
| Incident state: investigating | 조사 중 |
| Incident state: identified | 원인 파악 |
| Incident state: monitoring | 모니터링 중 |
| Incident state: resolved | 해결됨 |
| Incident state: maintenance | 유지보수 |
| Incident state: info | 업데이트 |
| Severity: minor / major / critical | 경미 / 주요 / 치명 |
| Active incidents | 활성 인시던트 |
| Ongoing maintenance | 진행 중인 유지보수 |
| Upcoming maintenance | 예정된 유지보수 |
| Past maintenance | 지난 유지보수 |
| Partial System Outage | 부분 시스템 장애 |
| Scheduled Maintenance | 예정된 유지보수 |

## Terminology (use these consistently in all files)

| English | Korean |
|---|---|
| check (n.) | 체크 |
| check group | 체크 그룹 |
| monitoring | 모니터링 |
| status page | 상태 페이지 |
| status update | 상태 업데이트 |
| incident | 인시던트 |
| alert | 경고 (rule/trigger) / 알림 (delivered message) |
| paging / alert notifications | 온콜 알림 / 경고 알림 |
| notification | 알림 |
| notification channel | 알림 채널 |
| notification method | 알림 방식 |
| escalation policy | 에스컬레이션 정책 |
| on-call | 온콜 |
| on-call schedule | 온콜 일정 |
| maintenance window | 유지보수 기간 (점검 기간) |
| subscriber | 구독자 |
| dashboard | 대시보드 |
| availability | 가용성 |
| uptime percentage | 가동률 |
| widget | 위젯 |
| two-factor authentication | 2단계 인증 |
| passkey | 패스키 |
| secret | 시크릿 |
| credential | 자격 증명 |
| quota | 할당량 |
| entitlement | 권한 |
| plan | 플랜 |
| seat | 시트 |
| vendor | 공급업체 |
| snooze | 알림 일시 중지 / 일시 중지 |
| flapping | 플래핑 |
| relapse | 재발 |
| confirmation / recovery period | 확인 기간 / 복구 기간 |
| fallback | 폴백 (대체) |
| impersonation | 사용자 사칭 |
| request header / response header | 요청 헤더 / 응답 헤더 |
| assertion (check) | 어서션 |
| assertion (SAML) | SAML 어서션 |
| SMS pumping | SMS 펌핑 (SMS pumping) |
| region | 리전 |
| agent | 에이전트 |
| worker | 워커 |
| private location | 프라이빗 위치 |
| incident publication | 인시던트 게시 |
| post-mortem | 포스트모템 |
| acknowledge (incident) | 확인 (인시던트); 확인됨 |
| sign in / sign out | 로그인 / 로그아웃 |
| organization | 조직 |
| team | 팀 |
| member | 멤버 |
| viewer | 뷰어 |
| invitation | 초대 |
| membership request | 가입 요청 |
| webhook | 웹훅 |
| token | 토큰 |
| error budget | 에러 버짓 |
| burn rate | 버닝 레이트 |
| probe | 프로브 (probe) |
| integration | 통합 |
| outage | 장애 |
| downtime | 다운타임 |
| SLO | SLO |

## What stays in English (identical-allowlist candidates)

Brands, products, protocols and formats are never translated: SolidPing,
HTTP, HTTPS, TCP, UDP, ICMP, DNS, TLS, SSL, MQTT, WebSocket, OAuth, OIDC,
SAML, TOTP, LDAP, API, URL, JSON, YAML, CSV, SVG, PNG, HTML, Markdown, Slack,
Discord, Telegram, WhatsApp, GitHub, GitLab, Google, Microsoft, Teams,
PagerDuty, Pushover, Mattermost, Matrix, Zulip, ntfy, Gotify, MCP, SLO, SLA,
AI, IPv4, IPv6, Esc, and channel brand labels. Sample values
(`https://example.com`, `ops@example.com`) are copied verbatim.

An entry belongs in the identical allowlist only when the Korean value is
genuinely identical to the English one, with the reason in the trailing
comment. Never add an allowlist entry to skip a string that has a natural
Korean equivalent: Korean renders almost every common noun in hangul
(`check` → 체크, `worker` → 워커, `region` → 리전 are loanwords written in
hangul, not English reuse).

## Default region word

The default region label is **기본** — `checks.json` key
`regionLabel.default`, and the same word everywhere "Default" names the
default region. `web/dash0/src/lib/region-label.test.ts` asserts this exact
value.

## Server email tone

Email catalogs (`server/internal/i18n/locales/ko/*.json`) are whole sentences
in an email body, not labels. Keep the tone of a careful operations notice:
complete sentences in 합니다체, polite but direct address, no abbreviations,
no English sentence structure. Greetings and sign-offs follow the existing
locales (no exclamation marks unless the English has one). Do not mirror
English word order; write natural Korean, keeping every `{placeholder}` intact.

Account email copy is also pinned in
`server/internal/handlers/emailpreview/locale_account_test.go`; subscriber
copy in `server/internal/handlers/statussubscribers/locale_subscriber_test.go`.
When a new language ships, both tables get a `ko` row that matches the catalog
exactly.

## Server date, duration and number formats

The server renders dates from catalog templates (`common.date.*`) with month
names from the catalog, and numbers/durations partly from CLDR. The Korean
catalog must use:

- **Duration units** (`common.duration`): `{n}일`, `{n}시간`, `{n}분`,
  `{n}초`, spaced when combined (`1일 2시간`, `1시간 5분`).
- **Short months** (`common.months.short`): `1월`, `2월`, …, `12월`.
- **Long months** (`common.months.long`): `1월`, `2월`, …, `12월` (identical
  to the short forms; Korean has no inflected month names).
- **Date templates** (`common.date`): `dateTime`
  `{month} {day}일 {time} {zone}`, `dateTimeYear`
  `{year}년 {month} {day}일 {time} {zone}`, `day` `{month} {day}일`,
  `dayYear` `{year}년 {month} {day}일`, `month` `{year}년 {month}`. So
  5 July 2026 12:00 CEST reads `7월 5일 12:00 CEST`, and a year is included
  as `2025년 7월 5일 12:00 CEST`; July 2026 as a report period reads
  `2026년 7월`.
- **Numbers:** Korean CLDR uses `,` as the thousands separator and `.` as the
  decimal separator, with no space before `%`: `1,234.5`, `99.95%`, `99.950`.
  The `printers` entry `language.Korean` supplies this; never localize digits.
- **List conjunctions** (`common.list`): `and` `{head} 및 {last}`,
  `or` `{head} 또는 {last}` (the vowel/allomorph variants mirror the base
  form).
