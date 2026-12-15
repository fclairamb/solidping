# Docs translation contract

You translate one English Markdown page of the SolidPing documentation into a
target locale. The English source is the only authority: translate everything
a reader should read, and leave everything a machine reads untouched.

## Input / output

- Source: `docs/<path>` (read it in full).
- Target: `i18n/<locale>/docusaurus-plugin-content-docs/current/<path>` — the
  same relative path, in the same directory shape.
- Write the complete translated file in one `write` call. Never modify the
  English source. Do not create scratch files, run `git`, or edit any other
  file (the manifest and link rewriting are handled centrally afterwards).

## Must stay byte-identical

1. **Fenced code blocks**, including the fence lines, language tag and the
   body. Comments in code examples are not translated. If a code block has a
   translatable title (`title="..."`), keep the title.
2. **Inline code** spans (`` `sp checks list` ``, env vars, flags, paths, types).
3. **Link targets**: markdown `](target)`, `href="..."`, reference definitions
   and images (`![alt](target)`). Translate the visible link text and image
   alt text only. Keep every target exactly as written in the English source —
   site-root docs links are deliberately written without the `/docs` prefix
   (for example `/features/incidents`), because Docusaurus prepends the site
   baseUrl and the locale prefix at render time. Relative links (`.md`,
   `../...`) stay as they are too.
4. **MDX/JSX syntax**: `import` lines, component names, props and expressions
   (`<Tabs>`, `<TabItem>`, `<DocCardList />`, `useBaseUrl(...)`). Translate
   plain text children and human-readable attributes (e.g. a tab `label`,
   `title`) where they are prose; keep technical values (ids, paths, `value`,
   `groupId`) unchanged.
5. **Admonition markers** (`:::note`, `:::tip`, `:::warning`, `:::info`,
   `:::danger`) and **heading anchors** (`{#anchor}`). Translate the text and
   the optional admonition title, not the marker.
6. **Front matter keys**: translate the values of `title`, `description` and
   `sidebar_label`; keep `slug`, `sidebar_position`, `id` and every other key
   and formatting unchanged.
7. **Structure**: same heading levels, same number of list items/table rows,
   no added or removed sections, no extra translation notes in the output.
   Keep relative anchors (`#some-anchor`) unchanged.
8. **Product and technical nouns** that are names, not prose: SolidPing, check,
   status page, incident, maintenance window, on-call, SLA/SLO, HTTP, MCP,
   Docker, Kubernetes, PostgreSQL, SQLite, Telegram, Slack, etc. are used as in
   the English text; translate the surrounding sentences.

## French style (when the target locale is `fr`)

- Formal register: **vouvoiement** ("vous", never "tu").
- Imperative for instructions: "Installez", "Créez", "Ouvrez", "Lancez".
- Gender-neutral wording where natural; avoid unnecessary gendered nouns when a
  neutral construction is available.
- French typography: non-breaking space before `:` `;` `!` `?` is optional in
  Markdown (do not insert unusual Unicode spaces); use regular spaces and
  guillemets `« … »` for quotes.
- Consistent vocabulary:

| English | French |
| --- | --- |
| check (monitoring object) | contrôle (the dashboard's term; use "vérification" only if it reads better, consistent per page) |
| status page | page de statut |
| incident | incident |
| maintenance window | fenêtre de maintenance |
| notification channel | canal de notification |
| on-call schedule | astreinte (planning d'astreinte) |
| escalation policy | politique d'escalade |
| dashboard | tableau de bord |
| worker | worker (or "agent de surveillance" when prose needs it, consistent per page) |
| self-hosted | auto-hébergé |
| uptime | disponibilité (temps de disponibilité) |
| response time | temps de réponse |
| downtime | indisponibilité |
| API key | clé d'API |
| environment variable | variable d'environnement |
| release | version / publication |
| quickstart | démarrage rapide |
| webhook | webhook |
| heartbeat | heartbeat (or "pulsation", keep consistent per page) |

Headings: use sentence case as in English (French naturally uses sentence
case). Do not add a trailing period to headings unless the English has one.

## Self-check before returning

- No English sentences left untranslated except code, identifiers, product
  names and UI literals quoted deliberately from the English text.
- Every fenced code block and every link target is identical to the source.
- The Markdown still renders: balanced JSX, no broken tables, no stray
  backticks.
- The output path is exactly the target path above.
