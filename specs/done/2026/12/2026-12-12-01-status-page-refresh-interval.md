---
model: sonnet
effort: medium
---

# Let a status page owner choose how often the public page refreshes

GitHub Issue: https://github.com/fclairamb/solidping/issues/1375

## Source

Requested on the SolidPing Discord (2026-12-11), filed by Florent. The owner of a status page wants to set
how often its public view refreshes, as a per-page setting (for example 15 s / 30 s / 1 min / 5 min / off),
available in the dashboard, the API, the CLI and the Terraform provider. The issue also asks that the
no-JS snapshot follow the same value, that TV mode could take it as an override, and that the
`Cache-Control` max-age be lined up with it so a short interval really shows fresher data.

The issue's description of today's behaviour is accurate (checked below).

## Problem

Four hard-coded freshness numbers, none of them owned by the page:

- **status0 SPA polling, 30 s**: `usePublicStatusPage` sets `refetchInterval: options?.refetchInterval ?? 30_000`
  (`web/status0/src/api/hooks.ts:522`), and the custom-domain hook does the same (`hooks.ts:950`). The page
  payload (`StatusPage` type, `hooks.ts:~288`) carries no interval, so the app has nothing else to read.
- **TV mode, 15 to 30 s**: `pollIntervalMs(state)` returns 30 s when operational, 15 s otherwise
  (`web/status0/src/lib/tv-board.ts:190-192`), applied in `web/status0/src/components/tv/tv-route.tsx:99`.
- **No-JS snapshot, 60 s**: `const noScriptRefreshSeconds = 60` (`server/internal/app/status0_noscript.go:40`),
  rendered into `<meta http-equiv="refresh">` (`status0_noscript.tmpl:2`, data at `status0_noscript.go:483`).
- **HTTP cache, 60 s + 30 s grace**: `statuspagecache.PageMaxAge = 60s` and `PageStaleWhileRevalidate = 30s`
  (`server/internal/statuspagecache/statuspagecache.go`, consts near lines 115-150), applied to the page,
  summary, badge and publications reads (`server/internal/handlers/statuspages/handler.go:627,646,709,758`,
  `server/internal/handlers/incidentpublications/handler.go:225`, `server/internal/app/custom_domain_routing.go:571`,
  `server/internal/app/server.go:3829`). The server-side memo `PageMemoTTL = 15s` sits under it.

So a 30 s poll mostly gets a cached copy up to 60 s (+30 s) old: lowering the client interval alone would
not make the page fresher. `selectorBackstopInterval` is pinned to `PageMaxAge`
(`server/internal/handlers/statuspages/selector.go:48`) and is not affected by a per-page value.

The `status_page` row (`server/internal/db/models/status_page.go`, e.g. `ShowAvailability` at line 96) has no
field for it, and the create/update requests (`server/internal/handlers/statuspages/service.go:~1124,~1182`)
and the CLI (`server/pkg/cli/statuspages.go`) expose none.

## Why a spec

- A DB migration (new `status_page` column, SQLite and PostgreSQL).
- A changed API resource and OpenAPI (new field on the status page create/update/read and public payloads),
  plus CLI, MCP tool, manifest apply/export and the separate `fclairamb/terraform-provider-solidping`.
- A small product decision on the allowed values and on TV mode (see Open questions).

## Proposal

1. **Model + migration.** Add `refresh_interval_seconds INTEGER NOT NULL DEFAULT 30` to `status_page`
   (next migration number in both `server/internal/db/sqlite/migrations/` and
   `server/internal/db/postgres/migrations/`, with the down files). `0` means "off" (no automatic refresh).
   `models.StatusPage.RefreshIntervalSeconds int`, default 30 in the constructor (`status_page.go:~236`) and
   an optional pointer in the update struct (`status_page.go:~274`), wired through `dbcontract/updates.go`,
   `sqlite.go` and `postgres.go` like `ShowAvailability`.
2. **Allowed values.** One Go list, `models.StatusPageRefreshIntervals = []int{0, 15, 30, 60, 300}`; the
   service rejects anything else with a validation error (400, field `refreshIntervalSeconds`). 15 s is the
   floor: it equals `PageMemoTTL`, so a shorter poll could only ever re-read the memo.
3. **API.** `refreshIntervalSeconds` on the authenticated status page read/create/update DTOs
   (`service.go`) and on the **public** page payload, so status0 can read it. Update the OpenAPI spec and
   regenerate `server/pkg/client/client_generated.go`.
4. **Cache alignment.** Replace the fixed `PageMaxAge` on the page, summary and publications reads (the
   badge can keep 60 s) with `statuspagecache.PageMaxAgeFor(intervalSeconds)`:
   `max-age = clamp(interval, 15 s, 60 s)`, and `60 s` when the interval is `0`. The stale-while-revalidate
   grace becomes `min(PageStaleWhileRevalidate, max-age / 2)` so a 15 s page is never served 30 s stale.
   Keep the package's doc block true (it explains the two freshness numbers): add the per-page rule to it.
   Gated pages stay `private, no-store` whatever the interval.
5. **status0.** `usePublicStatusPage` and the custom-domain hook use
   `page.refreshIntervalSeconds * 1000` once the first payload is known (`false` when `0`), falling back to
   30 s before it arrives; an explicit `options.refetchInterval` still wins.
6. **TV mode.** Keep `pollIntervalMs(state)` adaptive, but never poll more slowly than the page's interval:
   `min(pollIntervalMs(state), interval)` when the interval is non-zero; `0` (off) does not disable TV
   polling, since a wall screen that never refreshes is useless (see Open questions).
7. **No-JS snapshot.** `status0_noscript.go` takes the page's value for the meta refresh, with a floor of
   60 s (the snapshot is a full HTML render); `0` omits the `<meta http-equiv="refresh">` tag.
8. **Dashboard.** A "Refresh interval" select in `web/dash0/src/components/shared/status-page-form.tsx`
   (Off / 15 s / 30 s / 1 min / 5 min, default 30 s), `data-testid="status-page-refresh-interval-select"`,
   with i18n keys in every dash0 locale.
9. **CLI, MCP, manifests.** `--refresh-interval` on `status-pages create/update` (`server/pkg/cli/statuspages.go`),
   the field in `server/internal/mcp/tools_statuspages.go`, and in manifest apply/export
   (`server/internal/handlers/manifestapply/export.go` and its apply side), omitted from exports when it is the default.
10. **Terraform.** Open an issue or PR on `fclairamb/terraform-provider-solidping` adding an optional
    `refresh_interval_seconds` attribute (default 30, validator on the same list) once the API ships; link it
    from this spec's PR.
11. **Tests.**
    - Go: validation (accepts the list, rejects 10 and 45), create/update/read round-trip on both DBs,
      `PageMaxAgeFor` table test (0, 15, 30, 60, 300), an integration test asserting the public page's
      `Cache-Control` for a 15 s page (`max-age=15, stale-while-revalidate=7`) and a gated page (unchanged),
      and the no-JS template with 0 (no meta tag) and 300.
    - status0 Vitest: the hook's interval derivation and the TV `min()` rule (extend `tv-board.test.ts`).
    - dash0: Playwright on the form select (create a page with 1 min, reload, value kept).
12. **Docs.** The status page docs / wiki page listing page settings, and the CHANGELOG via the PR title.

## Open questions

1. **Does "off" stop TV mode polling?** Recommended: no, TV mode keeps its adaptive interval when the page
   is set to off; "off" only applies to the normal page and the no-JS snapshot. Trade-off: an owner who
   really wants zero polling from a kiosk can't get it, but a TV that silently freezes on a stale board is
   the worse failure.
2. **Value set.** Recommended: the fixed list `0, 15, 30, 60, 300`. Trade-off: less flexible than a free
   integer, but it keeps the cache math and the UI select simple; a free value can be added later without a
   migration.

## Resolved open questions

1. "Off" does not stop TV mode polling: TV mode keeps its adaptive interval when the page is set to off; off only applies to the normal page and the no-JS snapshot. (autopilot: recommended answer)
2. Use the fixed value list `0, 15, 30, 60, 300`. (autopilot: recommended answer)

## Closing the issue

This spec closes #1375. The implementing PR body **must** carry one `Closes #1375` line so the squash-merge
closes it. When the spec is archived to `specs/done/`, verify the issue is closed and, if the merge did not
close it, close it by hand:

    gh issue close 1375 --comment "Implemented by <PR or commit>; spec: <archived spec path>"
