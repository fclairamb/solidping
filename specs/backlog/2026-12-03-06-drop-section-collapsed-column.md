---
model: sonnet
effort: medium
pr: own
automerge: false
---

# Drop status_page_sections.collapsed_by_default (contract step)

**This spec may only be implemented once v0.64.0 has been released and deployed.**
The release that stops reading the column must be the one being replaced
(`wiki/conventions/database.md`, "Rolling deploys"), so it is a release after
v0.64.0.

## Problem

Spec 2026-12-03-05 moved a section's collapsed state into
`status_page_sections.settings.collapsedByDefault` (EXPAND step). v0.64.0 still
writes the legacy `collapsed_by_default` column and reads it as a fallback. The
top-level API field was already removed in v0.64.0, nothing is left to do on the
API.

## Proposal

1. **Migration** (next free number, both engines):
   - Postgres: `alter table status_page_sections drop column collapsed_by_default; -- contract-step: unread since v0.64.0`
   - SQLite: a table rebuild (`create ... _new`, copy, `drop`, `rename to`) per
     `wiki/conventions/migrations.md`, keeping every other column and index.
2. Stop writing the column: remove `StatusPageSection.CollapsedByDefault`, the
   mirror into the column in `postgres.go` / `sqlite.go`, and the dual write on
   create.
3. Remove the read fallback: `IsCollapsedByDefault()` reads only
   `Settings.CollapsedByDefault`.
4. Remove the legacy-column cases from the tests (fallback, dual write) and
   extend the migration test: the column is gone after the migration,
   `settings.collapsedByDefault` is untouched.
