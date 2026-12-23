# dash0 translations (en, fr, de, es, zh, ru, pl, ja, ko, it, uk, pt-BR, pt-PT)

Read when adding or changing any user-visible dash0 string.
Every user-visible string goes through `t()` and exists in all thirteen
`src/locales/<lang>/<namespace>.json` language directories (`en`, `fr`, `de`,
`es`, `zh`, `ru`, `pl`, `ja`, `ko`, `it`, `uk`, and the two Portuguese catalogs `pt-BR` and `pt-PT`; a bare `pt`
resolves to pt-PT — see `conventions/portuguese-translations.md`).
Translators can also work on Crowdin, synced to these files by a daily PR
(`conventions/crowdin.md`). Three unit
tests and one lint rule guard this (spec 2026-09-26-01 for the last two):

- `locale-parity.test.ts`: every locale has `en`'s keys. Plural leaves are compared by base key: a language must provide every category its `Intl.PluralRules` produces for realistic counts, so `ru`, `pl` and `uk` carry `_one`/`_few`/`_many`/`_other`, while `ja` and `ko` (like `zh`) need only `_other`. A leaf in a category the language never uses fails too: `zh`, `ja` and `ko` have `_other` only, never `_one` (Crowdin drops it on export, so it would reappear as a removal in every download PR).
- `translated-defaults.test.ts`: every `t("key", "default")` resolves to a real
  `en` key.
- `untranslated-values.test.ts`: a fr/de/es/zh/ru/pl/ja/ko/it/uk/pt-BR/pt-PT value identical to
  the `en` value fails, unless `src/locales/identical-allowlist.ts` names that
  key for that locale, including extra plural-category leaves. It also requires each
  translation to keep `en`'s `{{placeholders}}` and Trans `<tags>`, fails on stale
  allowlist entries, and checks
  `web/status0/src/locales` too (status0 has no unit-test runner). Add an
  allowlist entry only for a value that is right as-is (brand, protocol, sample
  value, a word spelled the same); translate everything else.
- `i18n-local/no-untranslated-jsx-text` (`eslint-rules/`, RuleTester controls
  next to it, run by `bun run test:unit`): JSX text children, string literal
  children, ternary branches and template-literal text, and the same forms in
  `aria-label` / `title` / `alt` / `label`, must go through `t()`. The rule's
  `allow` list in `eslint.config.js` holds whole-word brand, protocol, unit and
  command phrases only; text made of nothing else passes.
- Validators outside React (`components/checks/form/types/*.tsx` `toConfig`)
  use `validationMessage(key)` from `form/types/common.ts`, which reads
  `checks:validation.<key>` from the shared `@/i18n` instance.

The rule does not look at `placeholder` (mostly sample values like
`example.com`) or at strings built outside JSX (toast messages, summary lines in
helpers). When touching a form, sweep those by hand: list the string-literal
`placeholder=` attributes and `toast*("…")` calls in the files you changed
(`grep -nE 'placeholder="[^"]*[a-z]{2}|toast(\.[a-z]+)?\("' <files>`) and move
anything a user reads as prose into the locale files.

Terminology already chosen per locale, reuse it: fr "clé d'accès" (passkey),
"contrôle" (check), "astreinte" (on-call), vous; de "Passkey", "Check" (der Check, die Checks; compounds "Check-Typ", "Check-Gruppe"),
"Bereitschaft", Sie; es "llave de acceso", "comprobación", "guardia", tú; zh
"通行密钥" (passkey), "监控项" (check), "监控分组" (check group), "代理" (agent),
"工作节点" (worker), "私有位置" (private location), "故障" (incident),
"服务中断" (outage), "告警" (alert), "通知" (notification), "通知渠道"
(notification channel), "通知方式" (notification method), "告警升级策略"
(escalation policy), "告警通知" (paging), "值班" (on-call), "状态页" (status
page), "故障公告" (incident publication), "维护窗口" (maintenance window),
"可用性" (availability), "可用率" (uptime percentage), "小组件" (widget),
"双重验证" (two-factor), "密钥" (secret), "凭据" (credential), "额度"
(quota), "限额" (entitlement), "套餐" (plan), "席位" (seat), "服务商" (vendor),
"暂停通知" (snooze), "抖动" (flapping), "反复" (relapse), "确认时长" /
"恢复时长" (confirmation / recovery period), "兜底" / "回退" (fallback /
fall back to), "以其他用户身份查看" (impersonation), "请求头" / "响应头"
(request / response header), "校验" (check assertion: JSON, header, body,
AI contract), "断言" (SAML assertion: ACS, assertion attributes, keep the
protocol term), "短信流量欺诈" (SMS pumping), "已定位" /
"已确认" / "已解决" (identified / acknowledged / resolved), "轻微" /
"重大" / "严重" (severity), 称呼用"你"（不用"您"）；事件类型名用名词式
（"监控项创建"，不用"监控项已创建"）；不用破折号"——"，标签分隔用"·"。
pl "klucz dostępu (passkey)", "kontrola" (check), "dyżur" (on-call), "Ty" form;
see `conventions/polish-translations.md` for the exact terminology table.
ja "チェック" (check), "インシデント" (incident), "ステータスページ" (status
page), です/ます polite sentences, noun-form buttons (保存/キャンセル/削除/追加),
「」 quotes, full-width 。/、 punctuation, `_other`-only plurals; default region
word "デフォルト". See `conventions/japanese-translations.md` for the exact
terminology table.
ko "패스키" (passkey), "체크" (check), "체크 그룹" (check group), "온콜"
(on-call); 합니다체 sentences, noun-form buttons; see
`conventions/korean-translations.md` for the exact terminology table.
it "chiave d'accesso" (passkey), "controllo" (check), "reperibilità" (on-call), informal "tu";
see `conventions/italian-translations.md` for the exact terminology table.
uk "ключ доступу (passkey)", "перевірка" (check), "група перевірок" (check group), "чергування"
(on-call); polite "ви" sentences; see `conventions/ukrainian-translations.md` for the exact terminology table.
