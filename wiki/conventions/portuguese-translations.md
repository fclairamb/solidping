# Portuguese translations (pt-BR, pt-PT)

Read when translating a dash0, status0 or server string into Brazilian or
European Portuguese, or when a Portuguese string is reported as wrong.

Two Portuguese catalogs ship, and both are first-class: `pt-BR` (Brazil) and
`pt-PT` (Portugal). Bare `pt` resolves to **pt-PT**, regional tags resolve to
their own variant (`pt-BR`, `pt-PT`, and `pt-AO`/`pt-MZ`/`pt-GQ`/`pt-CV` fall
to `pt-PT`), anything else Portuguese falls back to English. General i18n rules
(locale parity, the identical-value test, the untranslated-JSX lint rule) are
in [dash0-translations.md](dash0-translations.md); this page only holds what is
specific to Portuguese.

## One text, two orthographies — do not copy-paste between variants

The catalogs differ in vocabulary, not only spelling. A pt-BR value pasted into
pt-PT reads as a mistranslation to a Portuguese reader. Translate each variant
from the English source, and never seed one from the other.

| Rule | pt-BR | pt-PT |
|---|---|---|
| Address | você (verb in the 3rd person) | você, avoided where possible: impersonal or infinitive ("Clicar em…", "Se pretendido") |
| Gerund | "carregando", "salvando" | "a carregar", "a guardar" |
| Pronoun placement | proclisis: "se você quiser" | enclisis: "se quiser" |
| Sidebar/capitalization | Sentence case ("Monitores") | Sentence case ("Monitores") |
| Decimal separator | 0,05 (comma) | 0,05 (comma) |
| Thousands separator | 10.000 | 10 000 (space, per portuguese CLDR) |
| Date | dd/mm/aaaa, 24h | dd/mm/aaaa, 24h |
| Time of day | "horário" | "hora" |
| Quotes | “aspas curvas” | «aspas angulares» |
| Ellipsis | … (one char) | … (one char) |

Sentence case everywhere, as in `en`: never Title Case. Plurals keep exactly
the suffixes the English key uses (`_one` / `_other`) — the parity test compares
keys, not CLDR categories.

## Terminology

Same word in both: monitor (a check), incidente, alerta, notificação, janela de
manutenção, disponibilidade, integração, selo (badge), plantão do texto de
severidade (menor/maior/crítica), orçamento de erro, causa raiz, oscilação,
reincidência, segredo, credencial, cota, assento, fornecedor, chave de acesso
(passkey), agente, worker, local privado, cabeçalho da requisição/resposta,
asserção SAML, asserção SAML never becomes "afirmação". `host` also stays
`host` in both variants — engineers say "host"/"hosts", never "anfitrião".

| English | pt-BR | pt-PT |
|---|---|---|
| check (n.) | monitor | monitor |
| check group | grupo de monitores | grupo de monitores |
| monitoring | monitoramento | monitorização |
| status page | página de status | página de estado |
| public status | status público | estado público |
| outage | indisponibilidade | indisponibilidade |
| up / down / degraded | operacional / em baixo / degradado | operacional / em baixo / degradado |
| on-call | plantão | piquete |
| paging | acionamento | chamada |
| uptime / uptime percentage | disponibilidade / percentual de disponibilidade | disponibilidade / percentagem de disponibilidade |
| escalation policy | política de escalonamento | política de escalonamento |
| scheduling | agendamento | calendarização |
| snooze | silenciar / silenciado | silenciar / silenciado |
| fallback | alternativa | alternativa |
| passkey | chave de acesso | chave de acesso |
| session | sessão | sessão |
| sign in / sign out | entrar / sair | iniciar sessão / terminar sessão |
| password | senha | palavra-passe |
| user | usuário | utilizador |
| team | equipe | equipa |
| register (v.) | cadastrar | registar |
| delete (v.) | excluir | eliminar |
| save (v.) | salvar | guardar |
| download (v.) | baixar | transferir |
| upload (v.) | enviar | carregar |
| manage (v.) | gerenciar | gerir |
| settings | configurações | definições |
| usage | uso | utilização |
| requests (list) | solicitações | pedidos |
| section | seção | secção |
| file | arquivo | ficheiro |
| screen | tela | ecrã |
| switch (org) | trocar | mudar |
| reset | redefinir | repor |
| fetch/search | buscar | pesquisar |
| URL/request header | cabeçalho da requisição | cabeçalho do pedido |
| response header | cabeçalho da resposta | cabeçalho da resposta |
| private location | local privado | local privado |
| dashboard | painel | painel |
| subscriber | assinante | subscritor |
| severity minor/major/critical | menor / maior / crítica | menor / maior / crítica |
| acknowledge (incident) | confirmar / confirmado | confirmar / confirmado |
| incident state | identificado / confirmado / resolvido | identificado / confirmado / resolvido |
| impersonation | ver como outro usuário | ver como outro utilizador |

## What stays English (identical-allowlist candidates)

Protocols, brands and formats stay as-is in both variants: HTTP, HTTPS, TCP,
ICMP, DNS, TLS, MQTT, WebSocket, OAuth, OIDC, SAML, TOTP, LDAP, API, URL, JSON,
YAML, CSV, SVG, PNG, HTML, Markdown, Slack, Discord, Telegram, GitHub, GitLab,
Microsoft, Google, MCP, SLO, SLA, "Esc", "v{{version}}", and short technical
labels a Portuguese engineer reads in English in the product ("Status",
"Uptime"? no — uptime is translated as disponibilidade).

Allowed-but-check rule: an entry belongs in `src/locales/identical-allowlist.ts`
only when the Portuguese value is genuinely identical to the English one, with
the reason in the trailing comment. Never use the allowlist to skip a word that
has a natural Portuguese equivalent.

## Server email tone (pt-BR, pt-PT)

Email catalogs (`server/internal/i18n/locales/<lang>/*.json`) are read outside
the dashboard: they are whole sentences in an email body, not labels. Keep the
tone of a careful operations notice and never abbreviate ("você recebeu", not
"vc recebeu"; "por favor", not "pfv").

- pt-BR: direct, "você", verbs in the 3rd person. "Você recebeu este e-mail
  porque…". No "tu".
- pt-PT: impersonal or the 3rd person; avoid "você" where the sentence works
  without it ("Recebeu este e-mail porque…", "A equipa do SolidPing"). Never
  the Brazilian gerund, never a clitic in proclisis ("o incidente que se
  iniciou", not "que se iniciou" → "que teve início").
- Placeholders are `{name}` (single braces, unlike dash0's `{{name}}`), inserted
  in one pass. Every translation keeps exactly the English placeholders.
- Plurals are `x_one` / `x_other` in both variants: `_one` for exactly 1,
  `_other` for everything else (0, 2, …). A pt-BR/pt-PT `_one` must still print
  `{count}`.
- Months (`common.months.long.*`) stay lowercase: janeiro … dezembro.
- Markup (`<strong>`, `<br>`) is copied verbatim; the token test compares tag
  names between languages.
