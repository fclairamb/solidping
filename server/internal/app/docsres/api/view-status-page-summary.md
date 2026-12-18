# Lightweight status summary for a status page

`GET /api/v1/status-pages/{org}/{slug}/summary`

Cheap "is it up?" companion to the full page view: overall status, per-category counts, page identity, and the canonical public URL — no sections, no per-resource history. Same visibility gate AND the same caching rule as the full page view: Cache-Control: public, max-age=60, stale-while-revalidate=30 for a `public` page, private, no-store (no grace window) for a `password` or `private` one (unlocked or not) and for every 401/404 answer. A disabled or non-public page returns 404, identical to a page that doesn't exist. No authentication required; a signed-in member of the page's organization (access_token cookie or bearer token, app host only, never a custom domain) also reads its `private` and `password` pages, without unlocking.

## Authentication

None, public endpoint.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `slug` | path | string | yes | Status page slug |
| `kiosk` | query | string | no | A page's kiosk (TV mode) token. A valid one grants read-only view of this one page: it bypasses the `password` unlock and makes a `private` page viewable, and the response is served `private, no-store` like an unlocked one. An invalid, revoked or absent token behaves IDENTICALLY — 401 STATUS_PAGE_LOCKED or 404 as the page's visibility dictates — so the parameter is never an oracle for whether a page or a token exists. A disabled page stays 404 regardless. |

## Responses

### 200

The status page summary

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `status` | string | yes | One of: `operational`, `degraded`, `partial`, `down`, `maintenance`, `unknown`. |
| `counts` | StatusCounts | yes | Tallies the page's resources per overallStatus category. |
| `counts.operational` | integer | yes |  |
| `counts.degraded` | integer | yes |  |
| `counts.partial` | integer | yes | Resources an open incident declares in partial outage. |
| `counts.down` | integer | yes |  |
| `counts.maintenance` | integer | yes |  |
| `counts.unknown` | integer | yes |  |
| `overallAvailabilityPct` | number (double) | no | Page-level uptime over the page's historyPeriod — the same number, by the same definition, as the full page view's field of this name. Omitted when the page hides availability or nothing has reported yet. |
| `page` | object | yes |  |
| `page.name` | string | yes |  |
| `page.slug` | string | yes |  |
| `page.url` | string (uri) | yes | The canonical public URL: the verified custom domain when active, otherwise the absolute /s/{org}/{slug} URL derived from the request host. |
| `generatedAt` | string (date-time) | yes |  |

### 401

The status page is password protected and the request carried no valid unlock cookie. The error `code` is `STATUS_PAGE_LOCKED`, deliberately distinct from a generic UNAUTHORIZED: it means "unlock me", not "log in" — public status pages have no accounts. Obtain the cookie from POST /api/v1/status-pages/{org}/{slug}/unlock and replay it.

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
