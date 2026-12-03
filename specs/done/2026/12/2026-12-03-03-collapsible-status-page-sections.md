---
model: sonnet
effort: medium
---

# Public status page sections cannot be collapsed

GitHub Issue: https://github.com/fclairamb/solidping/issues/1212

## Source

The reporter (an operator running a public status page with several sections)
says every section always shows its full content, so a large page is long to
read. They asked for collapsible sections that show a short summary when
closed (for example "8/10 healthy" with a green/orange/red marker).

The owner proposed a design in the issue comments and the reporter accepted it
("Yes, that'd work for me"). This spec follows that agreed design exactly; do
not reopen its choices.

## Problem

There is no notion of a collapsed section anywhere in the stack:

- `server/internal/db/models/status_page.go:613` `StatusPageSection` has no
  display flag; `status_page_sections` has no matching column.
- `server/internal/handlers/statuspages/service.go:844`
  `StatusPageSectionResponse` and `service.go:1184` `UpdateSectionRequest`
  (and `CreateSectionRequest`) carry no such field.
- The server computes the page-level status and counts once, in
  `enrichResourceInfo` (`service.go:4752`, returning
  `models.RollupPageStatus(rollupInputs)` at `service.go:4810`), but only for
  the whole page. Nothing per section, so status0 would have to recompute it,
  which the existing design forbids (status0, the summary endpoint and the
  badge must agree; see the comment at `service.go:748`).
- status0 renders every section the same way: `SectionCard`
  (`web/status0/src/components/shared/status-page-view.tsx:324`) always mounts
  every `MemoResourceCard`, with its availability bar and its response time
  chart (`status-page-view.tsx:276-309`). The header (`:343`) is a plain title.
- The dash0 status page editor
  (`web/dash0/src/routes/orgs/$org/status-pages.$statusPageUid.index.tsx`) has
  no per-section display option.

## Why a spec

- A DB migration (new column on `status_page_sections`, SQLite and Postgres).
- A changed API resource (`collapsedByDefault` on sections, new per-section
  status fields on the public payload, OpenAPI update).
- Over ~4 source files: model, migrations, service, handler tests, status0,
  dash0, i18n.

## Proposal

### Data model

- New migration pair for both engines (next free number in
  `server/internal/db/sqlite/migrations/` and
  `server/internal/db/postgres/migrations/`, following their `.tx.up.sql` /
  `.tx.down.sql` naming):
  `alter table status_page_sections add column collapsed_by_default boolean not null default false;`
  and the matching down migration. Existing sections stay expanded.
- `StatusPageSection` gains
  `CollapsedByDefault bool \`bun:"collapsed_by_default,notnull,default:false"\``.

### API

- `StatusPageSectionResponse` gains `CollapsedByDefault bool
  \`json:"collapsedByDefault"\``, on admin AND public payloads (it is a display
  setting, not topology, unlike `Selector`).
- `CreateSectionRequest` gains `CollapsedByDefault *bool` (absent = false);
  `UpdateSectionRequest` gains `CollapsedByDefault *bool` (absent = unchanged).
  Make sure any section copy path (page duplication, import/export, memo
  writes in `memo_writes.go`) carries the field.
- Per-section live status, computed by the server and returned on the public
  view paths only (same population rule as the page's `OverallStatus` /
  `StatusCounts`):
  - `StatusPageSectionResponse.Status string \`json:"status,omitempty"\``
    (operational | degraded | down | maintenance | unknown)
  - `StatusPageSectionResponse.StatusCounts *StatusCountsResponse
    \`json:"statusCounts,omitempty"\``
- Compute them in `enrichResourceInfo`: build one `[]models.PageResourceStatus`
  per section (same inputs and same disabled-check exclusion as the page
  rollup), call `models.RollupPageStatus` on each, and keep feeding the
  concatenation to the page-level rollup so the page result is unchanged. Do
  not add a second rollup function; `RollupPageStatus` and `PageStatusCounts`
  (`server/internal/db/models/page_status.go`) are the only source.
  An empty section is `operational` with zero counts, whatever
  `RollupPageStatus` returns for an empty slice; check and document it.
- Update `server/internal/app/openapi/openapi.yaml` (section schema, create and
  update bodies) and the API docs that describe sections.

### status0 (public page)

- Every section header becomes a toggle button (pattern:
  `web/status0/src/components/shared/incident-history.tsx:32`, a `<button>`
  with `aria-expanded` and `aria-controls`), with
  `data-testid="status-section-toggle"` and `data-section-slug`.
- The header always shows, open or closed: a coloured dot for the section
  status (reuse the existing status colours in `lib/status-style.ts`;
  `data-testid="status-section-summary-dot"`, `data-status`) and a count
  "x/y operational" (`data-testid="status-section-summary-count"`), where x is
  `statusCounts.operational` and y the sum of all counts. New i18n key in every
  status0 locale.
- Initial state: open unless `collapsedByDefault` is true AND the section
  status is `operational`. A section that is degraded, down, in maintenance or
  unknown opens by itself, so a status page never hides an outage. If the
  status changes on a refresh from operational to anything else, the section
  opens (until the visitor closes it again); never auto-close.
- A collapsed section renders no resource rows at all: no `MemoResourceCard`,
  so no availability bar, no response time chart and no `WhenVisible`
  observers. The stage-2 availability fetch stays page-wide (one request); the
  saving is rendering and chart mounting. Opening the section mounts the rows
  with the data already in the query cache.
- Toggle state lives in component state only (no persistence).
- Unchanged: the TV board (`components/tv/`), the embed widget, and the
  page-level header/summary.

### dash0 (editor)

- In the section create and edit dialogs of the status page editor, a switch
  "Collapsed by default" (`data-testid="section-collapsed-by-default-switch"`),
  off by default, with a one-line help text saying that a section that is not
  fully operational always opens on the public page. Wire it to
  `collapsedByDefault` on create and update. i18n in every dash0 locale.
- Show a small "Collapsed" hint on the section in the editor list
  (`data-testid="section-collapsed-badge"`).

### Out of scope (agreed in the issue)

- Remembering a visitor's open/closed choices.
- A page-level default for new sections.
- An "always collapsed" option.
- TV board and embed widget changes.

### Tests

- Go: migration round-trip on both engines; create/update/read of
  `collapsedByDefault` (absent on update leaves it unchanged); per-section
  `status`/`statusCounts` on the public view (one section all up, one with a
  down check, one in maintenance, one empty, one with a disabled check) and
  absent on admin payloads; the page-level `overallStatus`/`statusCounts`
  unchanged by the refactor.
- status0 Vitest or Playwright: a `collapsedByDefault` operational section
  starts closed, shows the dot and "x/y operational", renders no bar/chart
  (`resource-status-badge` absent inside it), opens on click; a
  `collapsedByDefault` section with a down resource starts open; a section
  without the flag starts open and can be closed.
- dash0 Playwright: toggling the switch persists and survives a reload.

## Closing the issue

This spec closes #1212. The implementing PR body **must** carry a
`Closes #1212` line so the squash-merge closes it. When the spec is archived to
`specs/done/`, verify the issue is closed and, if the merge did not close it,
close it by hand:

    gh issue close 1212 --comment "Implemented by <PR or commit>; spec: <archived spec path>"
