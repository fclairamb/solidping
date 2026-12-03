---
model: sonnet
effort: medium
pr: own
automerge: false
---

# Move a section's collapsed state into its settings JSON

## Problem

`collapsedByDefault` is a plain boolean column, `status_page_sections.collapsed_by_default`
(spec 2026-12-03-03, migration `049_v0_63_0`, shipped in v0.63.0). It is a
render-only knob, so per `wiki/conventions/database.md` ("Column or `settings`
JSON?") it belongs in `status_page_sections.settings`, which spec
2026-12-03-04 introduced in the unreleased migration `050_v0_64_0`.

Migration 049 is frozen and the previous release still reads and writes the
column during a rolling deploy, so the column cannot simply be dropped.

## Proposal

The "Rename a column" row of the expand/contract table
(`wiki/conventions/database.md`, "Rolling deploys"). This release is the
EXPAND step.

1. **Migration 050** (edited, both engines, not released yet): backfill
   `settings.collapsedByDefault = true` for every section whose
   `collapsed_by_default` is true. The column stays, no drop.
2. **Model**: `StatusPageSectionSettings` gains
   `CollapsedByDefault *bool \`json:"collapsedByDefault,omitempty"\``. The
   `StatusPageSection.CollapsedByDefault` column field stays, documented as
   legacy. One helper, `StatusPageSection.IsCollapsedByDefault()`, is the
   effective value: the settings key when present, else the legacy column (a row
   written by a previous-release pod mid-rollout only has the column).
3. **Writes**: every write of the setting goes to BOTH the settings key (the
   existing SQL merge) and the legacy column, so a previous-release pod sees the
   right value during the rollout. The database layer mirrors a non-nil
   `Settings.CollapsedByDefault` into the column on update; create sets both on
   the model.
4. **API**: `settings.collapsedByDefault` (always present in responses, false
   when unset) on section create/update requests and on admin and public
   responses, next to `settings.columns`. The top-level `collapsedByDefault`
   (shipped in v0.63.0 the day before) is **removed in this release**, with no
   alias: an API break accepted by the maintainer. A request that still sends it
   is handled like any unknown JSON key. The manifest export/import carries the
   value inside `settings`.
5. **Frontends**: status0 and dash0 read and write `settings.collapsedByDefault`
   only. Every `data-testid` is kept.
6. **Docs**: `web/docs/docs/features/status-pages.md`.

The CONTRACT step is `specs/backlog/2026-12-03-06-drop-section-collapsed-column.md`.

## Tests

- Migration (SQLite and Postgres, `server/internal/db/section_settings_test.go`):
  a section with `collapsed_by_default = true` before 050 reads
  `settings.collapsedByDefault = true` after it, one with false gets no key, and
  the down/up round trip still works.
- Read fallback: a row with only the legacy column true (settings `{}`) is
  reported collapsed, by the model helper and by the API.
- Dual write: after an update, the column and the settings key both hold the
  value.
- Handler tests (`collapsed_sections_test.go`): `settings.collapsedByDefault`
  create, update, absent-unchanged.
- Manifest round trip with `settings.collapsedByDefault`.
- Playwright: the existing collapsed-section specs (status0 and dash0) assert the
  new request and response shape.
