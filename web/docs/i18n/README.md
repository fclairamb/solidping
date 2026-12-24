# Documentation translations

The docs site (`web/docs`, published on https://docs.solidping.io) is translated with Docusaurus's built-in i18n.

## What is translated

Only the **hand-written pages** under `web/docs/docs/` (~96 pages). These stay in
English and are served as fallback inside every locale:

- `docs/api/**` — generated on every build from
  `server/internal/app/openapi/openapi.yaml`
- `docs/changelog.md` — generated on every build from the root `CHANGELOG.md`
- `docs/internal/**` — internal engineering notes

Locales: `en` (default), `fr`, `de`, `es`, `pt-BR`, `pt-PT`, `zh` — the same
codes as the dashboard (`web/dash0/src/locales`). Only `fr` is translated today.

## Directory layout

- `i18n/<locale>/docusaurus-plugin-content-docs/current/<path>.md(x)` —
  translated page, mirroring `docs/<path>.md(x)`.
- `i18n/<locale>/docusaurus-plugin-content-docs/current.json` — sidebar /
  category labels (authored ones translated; generated API labels stay English).
- `i18n/<locale>/docusaurus-theme-classic/{navbar,footer}.json` and
  `i18n/<locale>/code.json` — UI strings (navbar, footer, landing page).
- `i18n-manifests/<locale>.json` — per-page hashes proving which English source
  each translation came from (`update:i18n-manifest` writes it).

`DOCS_LOCALES` picks the locales of a build (see `docusaurus.config.ts`). It
defaults to `en` so local builds stay fast; docs.solidping.io is published with
every translated locale (`DOCS_LOCALES` in `.github/workflows/docs-deploy.yml`):

```bash
make build-docs DOCS_LOCALES=en,fr
```

English stays at `/<page>`; every other locale is at `/<locale>/<page>`
(e.g. `docs.solidping.io/fr/intro`).

## Adding or updating a translation

1. Generate skeletons for the locale (new keys only stay English; existing
   translations are preserved):

   ```bash
   cd web/docs
   DOCS_LOCALES=en,fr bun run write-translations --locale fr
   ```

2. See what is untranslated or stale:

   ```bash
   bun run check:i18n -- --list-stale --locale fr
   ```

3. Translate each page following `scripts/i18n/PROMPT.md`. Keep link targets
   and fenced code blocks byte-identical; only `title`/`description`/
   `sidebar_label` front-matter **values** are translated. Site-root docs links
   are written without a prefix (Docusaurus adds the baseUrl and the
   locale prefix), so never translate a target.

4. Pin heading anchors so translated headings keep the English ids (links and
   cross-page `#anchors` keep working in every locale). Requires a fresh
   English build because the ids are read from the built HTML:

   ```bash
   bun run build
   bun scripts/i18n/apply-source-anchors.ts --locale fr
   ```

5. Register the reviewed pages in the manifest and check:

   ```bash
   bun run update:i18n-manifest -- --locale fr
   bun run check:i18n
   ```

6. Build and verify the locale:

   ```bash
   bun run build:fr && bun run verify:i18n
   ```

## Scripts

| Script | Purpose |
| --- | --- |
| `bun run check:i18n` | CI gate: manifest/file consistency, link-target and code-fence equality; warns on stale/untranslated pages (`--list-stale` lists them) |
| `bun run update:i18n-manifest -- --locale fr` | Rewrite `i18n-manifests/<locale>.json` from the current files |
| `bun scripts/i18n/apply-source-anchors.ts --locale fr` | Pin `{#english-id}` on every translated heading |
| `bun run verify:i18n` | Post-build check that every translated page is served at its locale route, with the right `<html lang>` and translated title |
| `bun run build:fr` | Build English + French (`DOCS_LOCALES=en,fr bun run build`) |

The pure logic lives in `src/lib/translations.ts` and is unit-tested by
`bun run test:unit`.

## Notes

- Page `llms.txt` / `llms-full.txt` are generated per locale by
  `docusaurus-plugin-llms`; the API reference `.md` copies are re-rendered from
  the spec in every locale build by `scripts/gen-api-markdown.ts`.
- Translation staleness is a warning (English fallback keeps serving the old
  translation or English until someone updates it). Manifest/file
  inconsistencies are errors, and so are modified code fences, drifted link
  targets and changed headings on an up-to-date page. A stale page is not
  compared to its English source, which has moved on; re-translating it brings
  the comparison back.
- The hashes and the code fence comparison ignore the tag of
  `ghcr.io/fclairamb/solidping:<version>`: Renovate bumps it at each release,
  without updating the manifest.
- Adding a locale: add it to `ALLOWED_LOCALES` in `docusaurus.config.ts` (if
  new), run `write-translations --locale <code>`, translate, then add the
  `build:<locale>` script, update the CI step (both the build command and
  its `DOCS_LOCALES` env passed to `verify:i18n`) and the `DOCS_LOCALES` of
  `.github/workflows/docs-deploy.yml` in the same commit. Until
  that is done, a locale whose pages are translated is still warned about by
  `check:i18n` but not verified against a built site.
