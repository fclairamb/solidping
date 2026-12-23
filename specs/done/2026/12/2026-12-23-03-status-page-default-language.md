---
model: sonnet
effort: medium
pr: own
---

# A status page's default language has no dashboard control, cannot be cleared, and a visitor's pick is forgotten

GitHub Issue: https://github.com/fclairamb/solidping/issues/1771

## Source

Feature request #1771, with mockups in the issue. It asks for an optional **Default language** select in the status page form, an explicit `null` that clears the setting over the API, and a visitor's language pick remembered in `localStorage`.

The issue's diagnosis is right, with two corrections:

- **The proposed key is not page-scoped.** `solidping_status_lang:<slug>` collides on a shared host: slugs are unique per organization and pages live at `/{org}/{slug}`, so `/acme/status` and `/acmetech/status` would share a pick. This spec keys on the organization too.
- **The setting is not only a display default.** The server also writes generated publication text and subscriber messages in `page.Language` (see below). "From browser" means English there, and the form must say so.

## Problem

**Dashboard.** `web/dash0/src/components/shared/status-page-form.tsx` has no language field: not in `StatusPageFormData` (line 39), nor in the Display Options card (lines 551-718). `CreateStatusPageRequest` and `UpdateStatusPageRequest` in `web/dash0/src/api/hooks.ts` (lines 4716 and 4750) lack it too, although `StatusPage.language` is already typed (line 4538).

**API.** `UpdateStatusPageRequest.Language` is a plain `*string` (`server/internal/handlers/statuspages/service.go:1228`), so JSON `null` decodes to nil, like an omitted key, and both `UpdateStatusPage` implementations skip the column (`server/internal/db/sqlite/sqlite.go:6828`, `server/internal/db/postgres/postgres.go:6888`). An empty string is stored as `""` rather than `NULL`. Two precedents exist: the raw-body presence probe for `customDomain` (`handler.go:271`), and the "pointer to an empty string clears the column" convention of `CustomCSS` (`sqlite.go:6844`).

**Public page.** `web/status0/src/i18n.ts` detects from `["querystring", "navigator"]` only. `useLanguageFromPage` (`web/status0/src/hooks/useLanguageFromPage.ts`) then applies the page language, unless `?lang=` is present. `LanguageSwitcher` (`web/status0/src/components/shared/language-switcher.tsx:15`) changes the language and writes `?lang=` with `replaceState`; nothing is stored.

**Unaffected.** The no-JS snapshot reads `page.Language` and falls back to English (`server/internal/app/status0_noscript.go:101`); it must keep not varying per visitor.

**Where an unset language means English on the server.** `templatesFor(page.Language)` in `server/internal/handlers/incidentpublications/`, and `server/internal/handlers/statussubscribers/notifier.go:231`. No change needed there.

## Why a spec

- It changes an API contract (`PATCH` with `"language": null`) and `openapi.yaml`.
- It spans the server (both databases), dash0, status0, 13 locales and the docs: well over 4 source files and 150 lines.

## Proposal

### 1. API: `null` clears, omitted leaves unchanged

1. Add `LanguageSet bool` (`json:"-"`) to `UpdateStatusPageRequest`, filled by the existing presence probe in `Handler.UpdateStatusPage`, as `CustomDomainSet` is.
2. In `Service.UpdateStatusPage`, resolve it into `models.StatusPageUpdate.Language`:
   - `Language` non-nil: pass it on, as today (internal callers such as MCP and `manifestapply` do not set `LanguageSet`, and must keep working).
   - `Language` nil and `LanguageSet`: a pointer to `""`.
   - Otherwise nil: untouched.
3. In both `UpdateStatusPage` DB writers, `""` writes `language = NULL`, following `CustomCSS`. Document the three states on `StatusPageUpdate.Language`.
4. On create, treat `""` like an omitted language, so the column is `NULL`, never `""`.
5. Add no migration, and no backfill of existing rows. Every reader already treats `""` as unset.
6. In `server/internal/app/openapi/openapi.yaml`, update the `language` property of the update request (line 22913): `nullable: true`, as `customDomain` in the same schema (line 22972), with a description giving the three states. Describe `language` on the response and create schemas too.

Do not add validation of the code: the API accepts free-form tags today (`fr-FR` works), and rejecting them would break existing clients. MCP and config as code keep their behaviour: an empty or absent `language` means unchanged.

### 2. Dashboard: the Default language select

1. Add the select to the Display Options card of `status-page-form.tsx`, after the refresh interval, with `data-testid="status-page-language-select"`.
   - Options: **From browser** first, then `LANGUAGES` from `web/dash0/src/lib/languages.ts` in that order (13 codes, endonym labels, never translated).
   - Radix `SelectItem` refuses an empty value: use a sentinel such as `"browser"`, and map it at the edge.
2. Initial value: **From browser** when `initialData.language` is empty, else its supported equivalent (`fr-FR` shows Français). A stored tag we do not support shows as an extra option with its raw code, so the form never misreports what is saved.
3. Submit:
   - Create: send `language` only when a language is chosen.
   - Edit: send it only if the user changed the select: the code, or `null` for **From browser**. An untouched field is omitted, so saving another setting never rewrites `fr-FR` to `fr` or fills an unset page.
   - Carry it through `StatusPageFormData`, `status-pages.new.tsx` (line 101), `status-pages.$statusPageUid.edit.tsx` (line 75) and the request types (`language?: string | null` on update).
4. Next to the label, an information icon button (`data-testid="status-page-language-info"`, with an `aria-label`) explaining that `?lang=` in the URL overrides the default, for example `?lang=fr`.
   - It must work on touch: use the `Popover` primitive, since a hover tooltip does not open on a tap. Add the pattern to `design-reference.tsx` if it is not there.
5. A hint under the select: messages the server writes itself (automatic incident text, subscriber emails) use this language, or English with **From browser**.
6. Add the strings to `statusPages.json` in all 13 dash0 locales, really translated (the parity and untranslated-values tests enforce it).
7. Fix the comment on `StatusPage.language` in `hooks.ts` ("absent means English"): on the public page, absent means the visitor's browser language.

### 3. Public page: remember the visitor's pick

Resolution order, highest first: `?lang=`, the saved pick, the page's language, the browser's language, English.

1. New `web/status0/src/lib/language-preference.ts`:
   - `readSavedLanguage(org, slug)` and `saveLanguage(org, slug, code)`, on the key `solidping_status_lang:<org>/<slug>`.
   - Both swallow storage exceptions (blocked storage, sandboxed embeds, quota): the page must still render and the switcher still switch.
   - A stored value goes through `supportedLanguage`; an unknown one is ignored, not turned into English.
   - A pure function applying the resolution order, so it can be tested without React.
2. `useLanguageFromPage` takes the org, the slug and the page, and uses that function:
   - It never writes to storage. `?lang=` wins for the load and leaves the saved pick alone.
   - When the slug is in the route, apply the saved pick before the page has loaded, so the loading, locked (`UnlockForm`) and not-found states use it too.
   - On the default-page routes (`/{org}`, `/{org}/tv`) the slug is known once the page resolves: use `page.slug`, so both addresses of a page share one pick.
   - With no page language and no pick, resolve from the browser instead of keeping whatever an earlier page set in the same SPA session.
   - Wait for the page before falling through to the page or browser steps.
3. Update every caller: `status-page-route.tsx`, `default-status-page.tsx`, `index-page.tsx` (custom domain) and `tv/tv-route.tsx`.
4. `LanguageSwitcher` takes `org` and `slug` from `StatusPageView`, and saves the pick on click. This is the only write. It keeps setting `?lang=` in the URL as today, so copying the address still shares the language and an older `?lang=` never contradicts the new pick on reload.
5. `i18n.ts` keeps its detector order. Do not enable the detector's `localStorage` cache: it writes detected languages, not only picks, and it is not page-scoped.

### 4. Docs

- `web/docs/docs/features/status-pages.md`: the configuration table says Language is the "Locale used for date formatting" (line 384), which is wrong. Rename it to **Default language**, describe it, and add a short section with the resolution order, `?lang=` and the remembered pick. State the version that introduces the dashboard control and the remembered pick (the next minor, never announced as released).
- Same file, line 752: "its **Language** setting, English by default" describes the language you write updates in. Keep that meaning, with the new label.
- `wiki/api-specification/status-pages.md`: the three states of `language` on `PATCH`.

### Out of scope

- The Terraform provider and the Ansible collection, which live in other repositories. The provider reads an unset language back as `""` and may send it again; rule 1.3 makes that harmless (`NULL`).
- Sharing a pick between pages, or with the dashboard's `solidping_language`.

## Tests

- `server/internal/handlers/statuspages/` (handler level, the raw body matters), on a page set to `fr`:
  - `{"language": null}` clears it, and the response no longer carries `language`.
  - `{"name": "x"}` leaves `fr`. This is the negative case.
  - `{"language": ""}` clears it, and `{"language": "pt-BR"}` replaces it.
  - Creating with `""` stores no language.
- `server/internal/db/dbcontract/updates.go`: extend the "empty string clears" block (line 225) with `Language`, and assert it reads back nil on SQLite and Postgres.
- `server/internal/app/status0_noscript_test.go`: a page whose language was cleared renders in English.
- `web/dash0/src/components/shared/status-page-form.test.tsx`:
  - The select lists **From browser** and then the 13 codes.
  - A new page saves without `language`.
  - Editing another field of an unset page, and of an `fr-FR` page, omits `language`.
  - Going from `fr` back to **From browser** submits `null`.
- `web/status0/src/lib/language-preference.test.ts`:
  - Each step of the order wins over the ones below it.
  - Two organizations with the same slug do not share a pick.
  - An unsupported stored value is ignored, and a throwing `localStorage` neither breaks reading nor saving.
- `web/status0/e2e/` (new spec):
  - Pick Français, then open the page again without `?lang=`: still French.
  - Open `?lang=de`: German, and the next visit without it is French again.
  - A page set to `pt-BR`, first visited with a German browser (Playwright `locale`): Portuguese. Without a page language, the same visit is German (positive control).
- `web/dash0/e2e/status-pages.spec.ts`: set Français, save, reload, go back to **From browser**, save; the API then returns no `language`.
- The PR carries before and after screenshots of the form (desktop and mobile) and of the open info popover.

## To verify

- Whether committed generated clients need regenerating after the `openapi.yaml` change.
- Whether status0 already has component tests able to cover `useLanguageFromPage`; otherwise the pure function and the e2e spec cover it.

## Closing the issue

This spec closes #1771. The implementing PR body **must** carry `Closes #1771`. When the spec is archived to `specs/done/`, verify the issue is closed and, if it is not, close it by hand:

    gh issue close 1771 --comment "Implemented by <PR or commit>; spec: <archived spec path>"
