---
model: sonnet
effort: medium
pr: batch
automerge: false
---

# Public status page sections can only list their components in one column

## Problem

Issue #1220: a status page with many components needs a lot of scrolling. The
requester asks for a per-section setting to lay the availability rows out in
1, 2 or 3 columns, like other status page products do.

Today every section renders its resources as a single vertical list
(`SectionCard` in `web/status0/src/components/shared/status-page-view.tsx`),
and the whole page is capped at `max-w-3xl` (768px,
`status-page-view.tsx:645` header, `:695` body). Two columns of 90-day bars in
768px would be ~350px each, three columns ~230px: too narrow.

Sections have no JSON settings column. Their only display knob,
`collapsed_by_default` (spec 2026-12-03-03, migration `049_v0_63_0`), is a
plain column, shipped in v0.63.0.

## Proposal

The column count is read only while rendering, so per
`wiki/conventions/database.md` ("Column or `settings` JSON?") it goes in a
typed JSON `settings`, not in a column. Sections get that JSON column now, so
later section display knobs need no migration.

1. **Migration** (next free number after `049`, both
   `server/internal/db/postgres/migrations/` and
   `server/internal/db/sqlite/migrations/`, with down migrations):
   `alter table status_page_sections add column settings jsonb not null default '{}'::jsonb`
   (SQLite: `text not null default '{}'`). The default is what keeps the
   previous release's inserts working during a rolling deploy (expand/contract
   rule in `wiki/conventions/database.md`). Leave `collapsed_by_default` where
   it is: it is released, grandfathered like `custom_css`.
2. **Model** (`server/internal/db/models/status_page.go`, `StatusPageSection`
   ~line 613): `Settings StatusPageSectionSettings \`bun:"settings,type:jsonb,notnull"\``,
   with `StatusPageSectionSettings{ Columns *int \`json:"columns,omitempty"\` }`
   and `Scan`/`Value` like `StatusPageSettings`
   (`server/internal/db/models/status_page_settings.go`). nil `Columns` means 1.
   `StatusPageSectionUpdate` gains a settings patch field.
3. **DB writes** (`postgres.go` ~6645, `sqlite.go` ~6600, next to the
   `CollapsedByDefault` branch): merge in SQL, never read-modify-write in Go,
   reusing the pattern of `brandingSettingsMergePG` (`postgres.go:6463`) and
   `brandingSettingsMergeSQLite` (`sqlite.go:6419`). Section create writes the
   initial settings.
4. **API** (`server/internal/handlers/statuspages/service.go`):
   - `StatusPageSectionResponse` (~line 873) gains
     `Settings StatusPageSectionSettingsResponse \`json:"settings"\`` with
     `columns` always present (1 when unset), on admin AND public payloads
     (~line 5172 builds it).
   - `CreateSectionRequest` (~1213) and `UpdateSectionRequest` (~1228) gain
     `Settings *SectionSettingsRequest \`json:"settings,omitempty"\``; absent
     on update = unchanged, `columns` absent inside it = unchanged.
   - `columns` outside 1..3 → `400 VALIDATION_ERROR`.
   - OpenAPI: `StatusPageSection` schema (`openapi.yaml:17700`) and the
     section create/update request schemas.
   - Export/import: `ExportStatusPageSection`
     (`server/internal/handlers/checks/export_kinds.go:72`) carries
     `settings`; an import without it keeps the default.
   - MCP: if a tool documents section fields, add `settings.columns` there.
5. **status0** (`status-page-view.tsx`, `web/status0/src/api/hooks.ts` types):
   - A section with `columns > 1` renders its rows in a CSS grid:
     `grid-cols-1`, `md:grid-cols-2`, and `lg:grid-cols-3` only when
     `columns` is 3. A mobile viewport always gets one column.
   - In a multi-column section, hide the per-row response time chart. Density
     is the point. The availability bar stays: `lib/segment-layout.ts` already
     shrinks gaps on narrow rows.
   - Widen the page container (header and body, `:645` and `:695`) to
     `max-w-6xl` only when at least one section has `columns > 1`. A page
     where every section has one column must render exactly as today.
   - A collapsed section still renders no rows (spec 2026-12-03-03).
   - Rows in a grid need a visible separation once `divide-y` no longer
     applies (e.g. a border per cell); keep it consistent with the theme
     tokens.
6. **dash0** (`web/dash0/src/routes/orgs/$org/status-pages.$statusPageUid.index.tsx`,
   next to the collapsed-by-default switch, and `web/dash0/src/api/hooks.ts`):
   a "Columns" select (1/2/3), `data-testid="section-columns-select"`, sent on
   create and update. A small badge in the editor's section list when
   `columns > 1` (`data-testid="section-columns-badge"`). i18n in every dash0
   locale (`web/dash0/src/locales/*/statusPages.json`).

## Tests

- Migration round-trip on both engines: up adds `settings` defaulting to
  `{}`, existing rows decode to `columns` = 1, down removes it. Mirror
  `Migration049CollapsedByDefaultRoundTrip` in
  `server/internal/db/live_check_lock_test.go`.
- Dialect parity test: a settings patch on a section gives the same decoded
  result on SQLite and Postgres, including a patch that leaves `columns`
  unset (it must not clear an existing value).
- Handler tests (next to
  `server/internal/handlers/statuspages/collapsed_sections_test.go`): create
  without settings → `columns` 1; create with 3 → 3; update with 2 → 2;
  update without settings → unchanged; `columns` 0 and 4 → 400
  `VALIDATION_ERROR`; the public payload carries `settings.columns`.
- Export/import test: `settings.columns` survives an export and re-import.
- status0 Playwright (next to `web/status0/e2e/collapsible-sections.spec.ts`):
  a 3-column section shows its rows side by side on a desktop viewport (rows
  share a top offset) and stacked on a mobile viewport; a page whose sections
  all have one column keeps the narrow container (negative control); a
  multi-column section has no response time chart.
- dash0 Playwright (next to `web/dash0/e2e/status-page-collapsed-section.spec.ts`):
  setting Columns to 2 saves, reloads as 2, and shows the badge.

## To verify

- Whether any MCP tool describes section fields (grep the MCP tool
  definitions for `collapsedByDefault`).
- Whether the TV board (`web/status0/src/components/tv/`) reads sections and
  should ignore or honour `columns` (recommended: ignore, it has its own
  layout).
