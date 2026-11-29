---
model: sonnet
effort: medium
pr: own
automerge: false
---

# Status pages: a theme editor with a preset gallery in dash0

GitHub Issue: https://github.com/fclairamb/solidping/issues/1118

Part 2 of 2 of issue #1118. **Depends on part 1,**
`specs/todos/2026-11-29-01-status-page-theme-settings.md` (`settings.theme`, status0
rendering, the `sp:preview-theme` message): implement it only once part 1 is merged, or
stack this PR on part 1's.

## Source

Florent (issue #1118, 2026-11-29, label `autopilot`): status pages need brand theming
without writing CSS. This part is the dash0 editor: a gallery of preset themes, light/dark
tabs with one color field per token, a radius slider, the live iframe preview, and the docs.
The plan in the issue is followed as is.

## Problem

- The appearance route `web/dash0/src/routes/orgs/$org/status-pages.$statusPageUid.appearance.tsx`
  only edits custom CSS: a `CodeTextarea` (`custom-css-input`, line 172), a save button
  (`:198`), a starter template (`:209`) and an iframe preview (`custom-css-preview`, `:246`)
  driven by `postMessage` of `sp:preview-css` (`:37`, `:72`), saved through
  `useUpdateStatusPage` (`:51`, `:85`).
- There is no structured theme input, no presets, and no color-field primitive in
  `web/dash0/src/components/ui/` (no `color-*` component).
- E2E coverage lives in `web/dash0/e2e/status-page-appearance.spec.ts` (CSS preview, CSP,
  template, hooks, badge, widget).
- The docs have a `## Custom CSS` section in `web/docs/docs/features/status-pages.md:660`
  and nothing on themes.

## Why a spec

- A product/UX surface (gallery, tabs, per-token fields) plus a new design-system primitive.
- Over ~4 files: the route, a color field, the presets module and its contrast test, the
  design reference page, the E2E spec, the docs.

## Proposal

1. **Presets**: `web/dash0/src/lib/status-page-themes.ts` exports 5 or 6 presets
   (`{ id, name, theme }`, `theme` in the `settings.theme` shape of part 1), for instance
   *Default*, *Ocean*, *Forest*, *Sunset*, *Graphite*, *High contrast*. Picking one copies
   its `theme` into the form: no preset id is stored, so editing a preset later never
   changes a saved page.
2. **Color field primitive**: `web/dash0/src/components/ui/color-field.tsx`: a native
   `<input type="color">` and a hex text input kept in sync, a per-token reset button that
   clears the override (shows the inherited value as placeholder), invalid hex flagged
   inline. `data-testid` on each part (`color-field-<name>-picker`, `-hex`, `-reset`). Added
   to `web/dash0/src/routes/orgs/$org/design-reference.tsx`.
3. **Theme editor**, above the CSS editor on the appearance route (or as a
   `theme-editor.tsx` component next to it, to keep the route small):
   - A gallery row (`theme-preset-<id>` buttons, each with a small swatch).
   - Light / Dark tabs (`theme-mode-light`, `theme-mode-dark`, the existing `tabs.tsx`), one
     `ColorField` per token: brand, primary, background, foreground, card, card foreground,
     border, status ok, warning, error. A note under the dark tab that accent tokens left
     empty reuse the light ones.
   - A radius slider 0 to 24 px (`theme-radius`).
   - Save (`theme-save`) sends `{ settings: { theme } }`; *Reset theme* (`theme-reset`) sends
     `{ settings: { theme: null } }`. Both separate from the CSS save, which is unchanged.
4. **Preview**: the existing iframe follows the edited draft: on each (debounced) change post
   `{ type: "sp:preview-theme", theme, mode }`, `mode` being the selected tab, so the dark
   tab shows the dark variant without touching the visitor's stored preference. The CSS
   draft message keeps working next to it.
5. **Docs**: a `## Themes` section before `## Custom CSS` in
   `web/docs/docs/features/status-pages.md`: the tokens, the light/dark fallback rules, the
   cascade (built-in, theme, custom CSS), the API/CLI shape (`settings.theme`,
   `sp status-pages update --theme-file`). Regenerate the built and embedded copies the way
   the repo does (`web/docs/build/…`, `server/internal/app/docsres/…`).

## Tests

- `web/dash0/src/lib/status-page-themes.test.ts`: every preset passes WCAG AA (4.5:1) for
  foreground on background and on card, in light and dark (with the part 1 fallbacks
  applied for unset tokens); every color is `#rrggbb`. Negative case: the contrast helper
  rejects a known failing pair.
- `color-field` unit test: typing a hex updates the picker, an invalid hex is flagged and not
  emitted, reset emits `undefined`.
- `web/dash0/e2e/status-page-appearance.spec.ts`:
  - picking a preset changes the iframe's computed `--background` without saving (reload
    shows the old value);
  - saving a theme gives the expected computed `--background` on the public page in light,
    and the dark value after switching the visitor to dark;
  - custom CSS setting `--background` still overrides the theme;
  - the dark tab shows the dark variant in the iframe;
  - zero CSP violations on the themed public page.

## Closing the issue

This spec closes #1118 (with part 1). Its PR body **must** carry `Closes #1118`. The issue
was closed when the specs were filed; when this spec is archived to `specs/done/`, check that
#1118 is closed, and close it by hand if not:

    gh issue close 1118 --comment "Implemented by <PR or commit>; spec: <archived spec path>"
