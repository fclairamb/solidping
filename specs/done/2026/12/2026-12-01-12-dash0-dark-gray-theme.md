---
model: sonnet
effort: medium
pr: batch
automerge: false
---

# dash0: one neutral "Dark gray" theme and a "System" option on the theme switch

Requested in issue #1171.

## Problem

The dashboard has two themes, light and a navy-tinted dark. Every surface of the dark theme carries hue 262 (`web/dash0/src/index.css:207-275`, e.g. `--background: oklch(0.145 0.02 262)`), and there is no neutral alternative for users who find the blue tint tiring.

The switch is a two-state button (`web/dash0/src/components/ui/theme-toggle.tsx:17-49`). Once clicked it writes `localStorage.theme` and there is no way back to "follow the system preference".

## Proposal

Per browser only (`localStorage`). No server change, no API, status0 untouched.

1. **Storage**, compatible with status0, which reads the same `theme` key on the same origin (`web/status0/src/components/ui/theme-toggle.tsx:6`):
   - `theme`: `"light"`, `"dark"`, or absent. Absent means "System" (already the behaviour of `getInitialTheme`, `theme-toggle.tsx:5-9`).
   - New key `themeDarkVariant`: `"gray"` or absent. It only has an effect when the resolved theme is dark.
   - So the four choices are: Light (`theme=light`), Dark (`theme=dark`, no variant), Dark gray (`theme=dark`, `themeDarkVariant=gray`), System (`theme` removed; the variant key is kept, so a system-dark user who picked gray before stays gray).
2. **CSS** (`web/dash0/src/index.css`, after the `:root.dark` block at line 283): add a `:root.dark.dark-gray` block that overrides only the tinted neutral surfaces with chroma 0, keeping each lightness: `--background`, `--foreground`, `--card`, `--card-foreground`, `--control`, `--popover`, `--popover-foreground`, `--secondary`, `--secondary-foreground`, `--muted`, `--muted-foreground`, `--border`, `--input`, `--accent`, `--accent-foreground`, `--primary-foreground`, `--sidebar`, `--sidebar-gradient`, `--sidebar-border`, and a neutral `--page-glow` (or `none`).
   - Unchanged: `--primary`, `--ring`, `--primary-fill*`, `--primary-gradient`, `--brand*`, `--destructive*`, `--status-*`, `--chart-*`.
   - The sidebar element carries `class="dark"` in both themes (comment at `index.css:279-282`): the gray sidebar must apply only when `<html>` has `dark dark-gray`, never in light mode.
3. **Early script** (`web/dash0/index.html:22-30`): also add the `dark-gray` class on `<html>` when the resolved theme is dark and `themeDarkVariant === "gray"`, so there is no navy flash before React mounts. Keep it inline in the shell (its CSP hash comes from the embedded build), no `eval`.
4. **Switch** (`theme-toggle.tsx`): replace the two-state button with a dropdown menu using the shipped `DropdownMenu` primitive from the design reference. Four items: Light, Dark, Dark gray, System, with a check on the active one.
   - Keep `data-testid="theme-toggle"` on the trigger and add `theme-option-light`, `theme-option-dark`, `theme-option-dark-gray`, `theme-option-system` on the items.
   - "System" listens to `prefers-color-scheme` changes while selected.
   - The `className` prop stays (used by `AppSidebar.tsx` and `auth-split-layout.tsx`).
5. **Design reference** (`web/dash0/src/routes/orgs/$org/design-reference.tsx:775-790`): its own dark toggle writes `theme` directly. Make it use the same helper as the switch, and show the Dark gray variant.
6. **i18n**: add the four labels and the trigger's `aria-label` in `web/dash0/src/locales/{en,fr,de,es,zh}/common.json` (next to `switchToDarkMode`, line 14). Remove `switchToDarkMode` / `switchToLightMode` if nothing else uses them.
7. **Existing E2E**: `dark-mode.spec.ts`, `control-surface-elevation.spec.ts`, `electric-identity-app-chrome.spec.ts`, `electric-identity-primitives.spec.ts` and `status-page-appearance.spec.ts` reference the toggle. Update the ones that click it to pick a menu item.
8. **Docs / changelog**: one `CHANGELOG.md` entry (conventions in `wiki/conventions/changelog.md`).

Out of scope: more than one extra preset (Graphite, Charcoal...), any colour, font or radius editor, a server-side or per-user stored preference, status0.

## Tests

- `web/dash0/e2e/dark-mode.spec.ts` (or a new `theme-switch.spec.ts`):
  - Picking "Dark gray" puts `dark dark-gray` on `<html>`, and the computed `background-color` of `body` has equal R, G and B (positive control: with "Dark", B is greater than R).
  - After a reload the gray theme is applied before the app mounts (class present on `<html>` at `domcontentloaded`).
  - Picking "Light" after "Dark gray": no `dark` class, and the sidebar keeps its navy background (the gray block must not leak into light mode).
  - Picking "System" removes `localStorage.theme`, and the page follows `page.emulateMedia({ colorScheme })` in both directions without a reload.
  - `--status-ok` and `--primary` resolve to the same value in Dark and Dark gray.
  - Zero CSP violations on load with the gray theme stored (same assertion style as `status-page-appearance.spec.ts`).
- Contrast: body text on `--background` and `--muted-foreground` on `--card` stay at or above 4.5:1 in Dark gray.

## To verify

- Whether dash0 already ships a `DropdownMenu` primitive in the design reference (expected, not checked).
- Which of the five E2E specs actually click `theme-toggle` versus only setting `localStorage.theme`.
- Whether `status0/src/lib/preview-css.ts:163` (status page preview iframe) is affected by the new key. It should not be: it only reads `theme`.
