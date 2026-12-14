# Region management screens

## Problem

Regions could only be managed by writing parameters by hand:

- An org's default regions (the `default_regions` org parameter) had no route at all: the org
  parameters API lives under its own `usr.` namespace and cannot reach it.
- The cloud region list (`regions` system parameter) and the system default regions were only
  writable through the raw `/system/parameters` API or `SP_REGIONS`.
- An operator seeing "Region X offline" in the dashboard had no page showing what serves each
  region and what depends on it: `GET /system/regions/health` existed with no UI.

## Changes

### API

- `GET /api/v1/orgs/:org/regions/defaults` and `PUT` with `{ "regions": [...] }`, org admin
  only. Each region must be a cloud region or one of the org's private locations (`@slug`,
  legacy `@org/slug` normalized); otherwise `422 VALIDATION_ERROR`. An empty list deletes the
  parameter, so the org inherits again. The response gives `regions` (the org's own list) and
  `inherited` (system default regions, else every cloud region).
- `GET /api/v1/system/regions` and `PUT`, super admin only: `{ regions, defaultRegions,
  managedByEnv }`. Slugs match `^[a-z0-9][a-z0-9._-]{0,62}$` (never `@`), are unique, a missing
  name falls back to the slug, capabilities are never stored. `defaultRegions` must name listed
  regions; empty deletes the parameter. Removing a region that checks, jobs or live workers
  still use answers `409 CONFLICT` naming them: moving them is `POST /system/regions/migrate`'s
  job. `managedByEnv` is true when `SP_REGIONS` is set, since the server rewrites the list from
  it at every boot.

### Dashboard

- Organization → Settings: a "Default regions" card. A switch keeps the server's default (shown),
  or a picker chooses cloud regions and private locations. Existing checks keep their regions.
- Server → Regions (`/server/regions`): one row per cloud region with its status (online,
  asleep, offline, unused), live and awake workers, last check-in, checks and jobs (late ones
  counted), the default badge, and slugs found on checks or workers but not declared. A warning
  when `SP_REGIONS` pins the list.
- Server → Regions → Edit (`/server/regions/edit`): edit names and emojis, add regions, mark
  defaults, remove unused regions. An existing slug is read-only.

## Tests

- `internal/regions/manage_test.go`: org defaults (valid, unknown, foreign, clear), slug
  validation, system defaults.
- `internal/handlers/checks/region_config_test.go`: rename and add, refused removal of a region
  in use, unknown default.
- `src/lib/region-admin.test.ts`: status derivation, row join, draft validation.
