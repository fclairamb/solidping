---
model: sonnet
effort: medium
---

# The public status page labels response-time regions by slug instead of their display name

GitHub Issue: https://github.com/fclairamb/solidping/issues/1153

## Source

A user asks the public status page to show a region's name rather than its slug: a slug follows spelling rules and can't be changed after creation, so it makes a poor public label.

The maintainer answered on the issue: regions already have a name and an emoji, the page just never sends them. Plan: the backend adds the region name (and emoji) to each response-time series, resolved server-side for cloud and private regions; status0 displays the name and falls back to the slug; and private regions get a way to be renamed.

The report is right. One correction to the plan: renaming a private region already exists (`PATCH /api/v1/orgs/{org}/private-regions/{slug}` with `name` / `emoji`, `server/internal/handlers/agents/rename.go:39`, route `server/internal/app/server.go:1453`, and the dash0 edit page `web/dash0/src/routes/orgs/$org/organization.private-locations.regions.$slug.tsx`). Nothing to add there; the docs should point at it.

## Problem

- `server/internal/handlers/statuspages/service.go:992`: `ResponseTimeSeries` carries only `Region *string`, the raw stored key (`eu-west` for a cloud region, `@<slug>` for a private one, `regions.PrivateRegionSlug`, `server/internal/regions/regions.go:104`). `buildResponseTimeSeries` (`service.go:4386`, series built at line 4414) fills nothing else.
- The status page service has no access to region definitions; the names live in the regions service (`GetGlobalRegions`, `regions.go:175`; `GetOrgCustomRegions`, `regions.go:354`), which the dash0 API already uses (`server/internal/handlers/regions/service.go:88`, `:162`).
- status0 prints the key as is: the tooltip label (`web/status0/src/components/shared/response-time-chart.tsx:390`) and the legend (`response-time-chart.tsx:548`). The type is `web/status0/src/api/hooks.ts:82` (`region?: string`).

## Why a spec

- A changed public API response (the status page view gains fields, consumed by status0 and the embed widget).
- Cross-package wiring: the status page service needs the regions service, plus a status0 change and tests on both sides.

## Proposal

### Backend

- Add to `ResponseTimeSeries`: `RegionName *string json:"regionName,omitempty"` and `RegionEmoji *string json:"regionEmoji,omitempty"`. Keep `region` unchanged (stable key, used for colours and ordering).
- Inject a small interface into the status page service (`RegionLabels(ctx, orgUID) (map[string]RegionLabel, error)`), implemented over the regions service: cloud definitions keyed by slug, private definitions keyed by `regions.PrivateRegionSlug(slug)`. Wire it where the service is built (`server/internal/app/services/services.go`).
- Resolve once per page view (not per resource), and fill the two fields in `buildResponseTimeSeries`. Unknown key (a deleted region, a legacy row) or an empty name: leave the fields out. A lookup failure never fails the page: log it (`logLoadFailure`) and send slugs only.
- The page memo (15 s TTL, `statuspagecache.PageMemoTTL`) is enough for a rename to show up; no extra invalidation.
- Never expose anything else from the region (capabilities, agents) on the public page.

### status0

- `hooks.ts`: add `regionName?: string; regionEmoji?: string` to `ResponseTimeSeries`.
- `response-time-chart.tsx`: one helper `regionDisplay(series)` returning `"<emoji> <name>"` when a name is present, else the slug, else "Unknown region"; use it in the tooltip (line 390) and the legend (line 548). Keep `translate="no"`.
- Check the embed widget (`web/status0/src/embed/`) for any other region label and apply the same helper.

### Tests

- Go: a page with a check on a cloud region and on a private region whose name was set returns `regionName` / `regionEmoji` for both; a region with no definition keeps only `region`; a failing lookup still returns the page with slugs.
- status0 Vitest: the helper (name + emoji, name only, slug fallback, no region).
- Docs: mention in the status page docs that the chart shows region names, and that a private location is renamed from its edit page.

## Open questions

1. **Show the emoji?** Recommended: yes, `"<emoji> <name>"`, as dash0 does for regions. Trade-off: a flag emoji can render as two letters on Windows; the name stays readable either way.

## Closing the issue

This spec closes #1153. The implementing PR body **must** carry a `Closes #1153` line so the squash-merge closes it. The issue was already closed when this spec was written (the spec tracks it); when the spec is archived to `specs/done/`, verify it is still closed and, if it was reopened, close it by hand:

    gh issue close 1153 --comment "Implemented by <PR or commit>; spec: <archived spec path>"

## Resolved open questions

1. Show the emoji: label regions as `"<emoji> <name>"`, as dash0 does, falling back to the slug. (autopilot: recommended answer)
