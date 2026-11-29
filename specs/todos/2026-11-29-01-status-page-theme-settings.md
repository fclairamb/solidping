---
model: sonnet
effort: medium
pr: own
automerge: false
---

# Status pages: a structured `settings.theme` (light/dark CSS-variable overrides) rendered by status0

GitHub Issue: https://github.com/fclairamb/solidping/issues/1118

Part 1 of 2 of issue #1118. Part 2 (dash0 editor, preset gallery, docs) is
`specs/todos/2026-11-29-02-status-page-theme-editor.md` and builds on this one.

## Source

Florent (issue #1118, 2026-11-29, label `autopilot`) wants status pages to match a
customer's brand without writing CSS: per-page overrides of the color, card, status and
radius tokens, separate for light and dark, with sensible fallbacks, plus a small gallery of
presets. The issue carries the full plan and asks for delivery as two specs, two PRs: this
one (storage, rendering, API, CLI, MCP, usable through the API on its own) and the editor.

The issue's reading of the code is right on every point checked below.

## Problem

- `status_pages.settings` is already a typed jsonb/text blob, `models.StatusPageSettings`
  (`server/internal/db/models/status_page_settings.go:31`), with `availability` and
  `branding` sections. Adding a section needs no migration.
- PATCH semantics for sections exist for `availability` only: `parseSettingsField`
  (`server/internal/handlers/statuspages/handler.go:68`) decodes strictly
  (`DisallowUnknownFields`) and records presence (`handler.go:96`);
  `resolveSettingsUpdate` (`server/internal/handlers/statuspages/service.go:308`) replaces a
  present section, resets it on `null`, leaves an absent one untouched.
- `SettingsResponse` (`service.go:789`) only mirrors `availability`, and it is on both the
  admin and the public payload (`StatusPageResponse.Settings`, `service.go:709`), built by
  `convertSettingsToResponse` (`service.go:4763`).
- status0 tokens are plain CSS variables on `:root` (`web/status0/src/index.css:70`) and
  `.dark` (`index.css:161`). Custom CSS is a `<style>` rendered after them
  (`web/status0/src/components/shared/status-page-view.tsx:508`), with a live draft fed by
  `usePreviewCss` / `sp:preview-css` (`web/status0/src/lib/preview-css.ts:9`, `:59`).
  The only way to theme a page today is custom CSS, and a light-only
  `:root { --background: … }` also applies in dark mode, since `.dark` is on the same element.
- CLI: `server/pkg/cli/statuspages.go` (custom CSS via `--custom-css` / `--custom-css-file`,
  `statuspages.go:29`, `:188`). MCP: `server/internal/mcp/tools_statuspages.go`
  (`propCustomCSS`, `:22`, `:195`, `:234`). OpenAPI: `StatusPageSettings` in
  `server/internal/app/openapi/openapi.yaml:16784`.

## Why a spec

- New API surface: a new `settings.theme` section on write and read, an OpenAPI change, a CLI
  flag and MCP tool properties.
- Several subsystems (Go model and validation, OpenAPI and generated clients, status0
  rendering and preview protocol, CLI, MCP), well over ~4 files.

## Proposal

### 1. Model and validation (Go)

1. `models.StatusPageSettings` gets `Theme *ThemeSettings \`json:"theme,omitempty"\``:
   ```go
   type ThemeSettings struct {
       Radius *int         `json:"radius,omitempty"` // px, 0..24, both modes
       Light  *ThemeTokens `json:"light,omitempty"`
       Dark   *ThemeTokens `json:"dark,omitempty"`
   }
   type ThemeTokens struct {
       Brand, Primary, Background, Foreground, Card, CardForeground, Border,
       StatusOk, StatusWarning, StatusError *string // json camelCase, omitempty
   }
   ```
   A nil-safe accessor like the branding ones (`status_page_settings.go:60`).
2. `SettingsInput` gets `Theme` plus `ThemeSet bool`, set in `parseSettingsField` next to
   `AvailabilitySet` (`handler.go:96`). Unknown keys inside `theme`, `light`, `dark` are
   rejected by the existing strict decoder (VALIDATION_ERROR).
3. `resolveSettingsUpdate` (`service.go:308`): same semantics as `availability`: present
   object replaces the section as a whole, `null` resets it to nil, absent leaves it. The
   create path (`service.go:1279` area) accepts it too.
4. `validateThemeSettings`: every color matches `^#[0-9a-fA-F]{6}$` (stored lowercased),
   `radius` in `[0, 24]`. Errors map to VALIDATION_ERROR with a `settings.theme.<mode>.<token>`
   field name, through the same mapper as the thresholds (`handler.go:104`). An empty theme
   (`{}` or modes without tokens) is valid and stored as given.
5. `SettingsResponse` gets `Theme`, filled by `convertSettingsToResponse`, so it reaches both
   the admin and the public payloads. No entitlement check (free, like custom CSS).

### 2. OpenAPI, generated code, CLI, MCP

1. `openapi.yaml`: `ThemeSettings` and `ThemeTokens` schemas (`additionalProperties: false`,
   color `pattern`, radius `minimum`/`maximum`), referenced from `StatusPageSettings`; the
   response side follows. `make generate` (Go client, dash0/status0 types, `docsres`,
   `llms-full.txt`).
2. CLI: `sp status-pages update --theme-file theme.json` (and on create): the file is the
   `theme` object; `--theme-file -` reads stdin; `--reset-theme` sends `null`. Mutually
   exclusive with each other, like `customCSSFlag` (`statuspages.go:188`).
3. MCP: a `theme` object property on the status page create/update tools, with the same
   null-resets semantics, and the theme echoed in the get output.

### 3. status0 rendering

1. `web/status0/src/lib/theme-css.ts`: pure `themeToCss(theme): string` (empty string for an
   absent or empty theme). Light block `:root:where(:not(.dark)) { … }`, dark block
   `.dark { … }`. Both have the specificity of the built-in `:root` / `.dark` blocks, so the
   theme wins by document order and custom CSS still wins over it.
2. Fallbacks:
   - An unset token keeps the built-in value of its mode (it is simply not emitted).
   - Accent tokens (`brand`, `primary`, `statusOk`, `statusWarning`, `statusError`) set only
     in light are emitted in dark too. Surface tokens (`background`, `foreground`, `card`,
     `cardForeground`, `border`) never cross modes.
   - `radius` emits `--radius: <n>px` in both blocks (the light selector excludes `.dark`,
     so a light-only declaration would not reach dark mode).
3. Derived tokens, emitted in the same block as their source:
   - from `primary`: `--primary-gradient` (flat: the same color), `--ring`, `--chart-1`;
   - `--brand-foreground`, `--primary-foreground`, `--gradient-foreground`: `#000000` or
     `#ffffff` by relative luminance (WCAG formula) of their background;
   - `--popover` / `--popover-foreground` follow `card` / `cardForeground`;
   - `--status-<x>-foreground`: `color-mix(in oklab, var(--status-<x>) 25%, var(--foreground))`
     (exact mix to tune against the built-in ones, see To verify).
4. `status-page-view.tsx:508`: render `<style data-testid="status-theme-css">` with the
   `themeToCss` output right before the custom CSS `<style>`, only when non-empty. React
   escapes text children, and colors are validated hex, so nothing to sanitize.
5. Preview: in `preview-css.ts`, a second message type `sp:preview-theme`
   (`{type, theme, mode: "light" | "dark" | null}`), same guards as `sp:preview-css` (same
   origin, shape check, only with `?preview=1`). `usePreviewTheme(fetched)` returns the draft
   theme; `mode` forces `html.dark` on or off for the preview without writing the visitor's
   stored preference, `null` hands control back to it. Document the message in the file
   header so part 2 can rely on it.

## Tests

- `server/internal/handlers/statuspages/*_test.go`: PATCH round trip of `settings.theme` on
  SQLite and PostgreSQL (the repo's dual-dialect test setup), section replaced as a whole,
  `null` resets, absent leaves `availability`/`branding`/`theme` untouched; rejected: unknown
  token key, `#fff`, `red`, `#12345g`, radius `-1` and `25`, each a VALIDATION_ERROR naming
  the field; the public payload carries `settings.theme`.
- `web/status0/src/lib/theme-css.test.ts`: empty theme gives `""`; light-only surface token
  absent from the dark block; light-only accent present in both; derived tokens
  (gradient, ring, chart-1, popover, foreground black/white on a light and a dark color);
  radius in both blocks.
- `web/status0/src/theme-tokens.test.ts` (existing cascade test): the theme block beats the
  built-in tokens and loses to custom CSS, in both modes.
- `preview-css` tests: `sp:preview-theme` accepted only same-origin, in preview mode, with a
  valid shape; `mode` toggles `html.dark` without touching localStorage.
- `server/pkg/cli`: `--theme-file` sends the object, `--reset-theme` sends `null`, both
  together is an error.

## To verify

- The exact `color-mix` ratio for `--status-*-foreground` so a themed status color keeps
  the readability of the built-in pairs (`index.css`, the `--status-*` block).
- Whether the MCP status page tools share one property builder for create and update
  (`tools_statuspages.go:195`) so `theme` is added once.

## Closing the issue

This spec and `specs/todos/2026-11-29-02-status-page-theme-editor.md` together close #1118.
The issue was closed when the specs were filed; when this spec is archived to `specs/done/`,
check that #1118 is closed, and close it by hand if not:

    gh issue close 1118 --comment "Implemented by <PR or commit>; spec: <archived spec path>"

Its PR body carries `Refs #1118` (the second PR carries `Closes #1118`).
