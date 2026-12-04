# Owners can hide the public page's email-subscription widget

## Problem

The public status page always renders the visitor email-subscription widget
(`web/status0/src/components/shared/subscribe-widget.tsx` — email double
opt-in + RSS/Atom link). Some owners do not want third-party signups on their
page, and unlike `showAvailability` / `showResponseTime` / `hideBranding`
there is no flag to turn it off.

## Decision

A plain top-level boolean column, joining the `Show*` family:

- `status_pages.show_subscriptions` (JSON `showSubscriptions`), **default
  TRUE** — the widget stays on for existing pages (backward compatible);
  owners opt OUT per page. Not `hideBranding` style (JSON settings +
  entitlement-gated): this widget has no entitlement.
- Migration `051_v0_65_0` (both dialects, up + down). Never edit tagged
  migrations (050 is tagged).
- Model field after `ShowResponseTime`, true-by-default in
  `models.NewStatusPage`, `ShowSubscriptions *bool` on
  `models.StatusPageUpdate` and on the create/update request structs. The
  single `StatusPageResponse` carries the field on admin AND public payloads
  — status0 gates the widget on it.
- Plumb-through for parity with `showResponseTime`: export/import
  (`export_kinds.go`), manifest apply diffs, MCP tool props, OpenAPI
  (StatusPage + create/update request schemas), generated client left to the
  batch regen per `wiki/conventions/generated-client.md`.
- status0 wraps the subscribe section in `{page.showSubscriptions && ...}`.
- dash0: type fields, form toggle (`status-page-form.tsx`), create/update
  routes, i18n label + hint in all five locales, onboarding-wand sets it true.
- Docs: one line in `web/docs/docs/features/status-pages.md` (subscribers §).

## Files touched

- `server/internal/db/sqlite/migrations/051_v0_65_0.tx.{up,down}.sql`
- `server/internal/db/postgres/migrations/051_v0_65_0.tx.{up,down}.sql`
- `server/internal/db/models/status_page.go`
- `server/internal/db/{postgres/postgres.go,sqlite/sqlite.go}`
- `server/internal/handlers/statuspages/service.go`
- `server/internal/handlers/statuspages/{create_zero_flags_test.go,public_subscriptions_test.go}`
- `server/internal/db/{sqlite/zero_value_create_test.go,postgres/zero_value_create_postgres_test.go}`
- `server/internal/handlers/checks/export_kinds.go`
- `server/internal/handlers/manifestapply/pages.go`
- `server/internal/mcp/tools_statuspages.go`
- `server/internal/app/openapi/openapi.yaml`
- `web/dash0/src/api/hooks.ts`, `src/components/shared/status-page-form.tsx`,
  `src/routes/orgs/$org/status-pages.new.tsx`,
  `src/routes/orgs/$org/status-pages.$statusPageUid.edit.tsx`,
  `src/lib/onboarding-wand{,.test}.ts`,
  `src/locales/{en,de,es,fr,zh}/statusPages.json`, `e2e/magic-wand.spec.ts`
- `web/status0/src/api/hooks.ts`,
  `src/components/shared/status-page-view.tsx`
- `web/docs/docs/features/status-pages.md`
