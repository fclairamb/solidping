# Crowdin

Read when setting up Crowdin, adding a language, or handling a Crowdin pull
request. Translators start from `CONTRIBUTING.md` § Translations.

Crowdin (https://crowdin.com/project/solidping) lets people translate SolidPing
in a web editor, without editing JSON or opening a PR. English stays the source
and lives in the repository; the other languages are synced both ways by
`.github/workflows/crowdin.yml`, configured by `crowdin.yml` at the root.

## What is synced

| Source (en) | Translations |
|---|---|
| `web/dash0/src/locales/en/*.json` | `web/dash0/src/locales/<lang>/` |
| `web/status0/src/locales/en/*.json` | `web/status0/src/locales/<lang>/` |
| `server/internal/i18n/locales/en/*.json` | `server/internal/i18n/locales/<lang>/` (emails) |

`<lang>` is the code the apps use: `fr`, `de`, `es`, `zh`, `ru`, `pl`, `ja`, `ko`, `it`, `uk`, `pt-BR`, `pt-PT`
(Crowdin's `es-ES` and `zh-CN` are mapped). The docs site (`web/docs`) is not
synced: it builds English only until the i18n pipeline of PR #1484 lands, and
`crowdin.yml` holds the commented block to enable then.

## The two directions

- **Upload**, on each push to `main` that touches a locale file: the English
  sources, and the translations committed with them. A code PR still adds its
  keys in all thirteen languages (the parity tests require it), and the upload
  hands those translations to Crowdin.
- **Download**, right after each upload, daily at 05:17 UTC, and by hand
  (Actions → Crowdin → Run workflow, which uploads first): one PR,
  `chore(i18n): sync translations from Crowdin`, on the `l10n_crowdin` branch,
  updated in place until it merges. Running it after every upload keeps it
  based on the current `main`, so it never reverts a translation that landed
  after it was built. It runs the normal CI. Review it like any translation PR:
  the [dash0 rules](dash0-translations.md) and the per-language terminology apply.

Key order: Crowdin writes each file in the order of the English source, moves
i18next plural keys (`_one`, `_other`...) to the end of their object and drops
the final newline. The download job runs `node scripts/i18n-normalize.mjs`
before opening the PR, which rewrites every catalog in en's key order (plural
forms grouped where en has them) with a final newline, so the PR shows only
real text changes. Run the same script after a hand edit that adds keys;
`make lint-i18n` (`node scripts/i18n-normalize.mjs --check`) lists the files out of order.

Precedence: imported translations are not approved. A translation approved on
Crowdin wins over the repository's copy; an unapproved one is replaced by the
next upload when the repository has a different text. To make a Crowdin fix
stick, approve it (proofreader role), or merge the download PR before the next
change to the same key lands on main.

A string that nobody translated on Crowdin is exported as the English text, so
`untranslated-values.test.ts` fails on the download PR: translate it on Crowdin
(or add it to `identical-allowlist.ts` when English is right) and run the
workflow again.

## One-time setup

1. Create the project on crowdin.com: source language English, target
   languages French, German, Spanish, Chinese Simplified, Russian, Polish, Japanese, Korean, Italian, Ukrainian,
   Portuguese (Brazilian), Portuguese. Public project.
2. Ask for the free open-source plan (https://crowdin.com/page/open-source-project-setup-request):
   the Free plan's word limit is reached by the existing translations.
3. Account settings → API → new personal access token with the Projects
   scope. Repository secrets: `CROWDIN_PROJECT_ID` (the numeric id shown in
   the project's Tools → API; the token's owner must manage the project) and `CROWDIN_PERSONAL_TOKEN`. `CI_PAT` already
   exists for `auto-merge.yml`.
4. Seed Crowdin with what the repository already has: run the workflow's
   upload once, by pushing a change to a locale file, or locally with the
   Crowdin CLI: `crowdin upload sources && crowdin upload translations`.
5. Optional: enter the per-language terms of [dash0-translations.md](dash0-translations.md)
   in the Crowdin glossary, so translators see them in the editor.

Until the secrets exist, both jobs exit with a notice and stay green.

## Adding a language

A new language can be translated on Crowdin as soon as it is a target there.
It reaches the repository only when the code loads it:

1. Add its directory with the translated files (run the download with the
   language in `export_languages`, or take Crowdin's build).
2. Wire it: `web/dash0/src/lib/languages.ts`, a bundle in
   `web/dash0/src/locales/bundles/`, the loader in `web/dash0/src/i18n.ts`,
   `web/status0/src/lib/languages.ts` and `web/status0/src/i18n.ts`, the
   server's `i18n.Supported()` (`server/internal/i18n/i18n.go`), and the `LANGS` lists of
   `locale-parity.test.ts` and `untranslated-values.test.ts`.
3. Add its Crowdin id to `export_languages` in `crowdin.yml` (and a
   `languages_mapping` entry if its two-letter code is not the code we use).
   Nothing to do on crowdin.com: the upload job runs
   `scripts/crowdin-languages.mjs`, which adds to the project every language of
   `export_languages` it lacks (it never removes one). Without that, the
   download fails with "Language 'xx' doesn't exist in the project".

Plural forms: dash0 and status0 files are `i18next_json`, so Crowdin asks
each language for its own plural categories (ru, pl and uk one/few/many/other,
it one/other, zh, ja and ko other only) and the parity test checks them against `Intl.PluralRules`, both ways:
a missing category fails, and so does an extra one (a zh `_one`), which
`scripts/i18n-normalize.mjs` removes. The server
catalogs stay plain `json` (en's `_one` / `_other` in every language), because
the Go `Tn` pairs those two only.

Crowdin cannot change the type of a file it already has: switching a file's
`type` means deleting it on Crowdin (Sources → Files), then running the
workflow by hand, which uploads it again with its translations from the
repository.
