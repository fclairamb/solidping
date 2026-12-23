# Status Pages

Status pages, their sections and resources, subscribers (double opt-in for
email, operator-registered for webhook/Slack), status updates, brand assets,
and the public read surfaces.

## Pages

### GET /api/v1/orgs/:org/status-pages
List status pages. Auth: required

### POST /api/v1/orgs/:org/status-pages
Create a status page. Auth: required

### GET /api/v1/orgs/:org/status-pages/:statusPageUid
Get a status page. Auth: required

### PATCH /api/v1/orgs/:org/status-pages/:statusPageUid
Update a status page. Auth: required

`refreshIntervalSeconds` (create, update, read and the public page payload) is how often the
public page refreshes itself: one of `0` (off), `15`, `30` (default), `60`, `300`; anything else
is a 422 validation error on `refreshIntervalSeconds`. The page, summary and publications reads
send a `Cache-Control` max-age equal to the interval clamped to 15-60 s (60 s when off), so a short
interval really shows fresher data. CLI: `--refresh-interval`; manifests: `refreshIntervalSeconds`.

`language` is the page's default language (a code such as `fr` or `pt-BR`). On `PATCH` it has
three states: a value sets it; `null` or `""` clears it (stored as `NULL`, absent from
responses, and the public page follows the visitor's browser); an omitted key leaves it
unchanged. On create, `""` is the same as omitting it. The code is not validated. MCP and
config as code treat an empty or absent `language` as unchanged.

### DELETE /api/v1/orgs/:org/status-pages/:statusPageUid
Delete a status page. Auth: required

#### Visibility, password protection and white label (spec 2026-08-21-07)

`visibility` takes three values:

| Value | Public endpoints answer | Meaning |
|---|---|---|
| `public` | the page | World-readable. |
| `private` | `404 STATUS_PAGE_NOT_FOUND` | Hidden entirely — indistinguishable from a page that does not exist. |
| `password` | `401 STATUS_PAGE_LOCKED` | Shared with a secret; unlockable (see the unlock endpoint below). |

Related fields on create/update:

| Field | Direction | Notes |
|---|---|---|
| `password` | write-only | Required when switching to `password` unless one is already stored. Empty string clears it (refused while visibility is still `password`). Minimum 6 characters. Never echoed. |
| `hasPassword` | read-only | Whether a password is stored. The hash is never serialized. |
| `hideBranding` | read/write | The page's white-label OPT-IN. On admin payloads this is the raw stored value; on the PUBLIC payload it is already ANDed with the org's `whiteLabel` entitlement. |
| `whiteLabelAllowed` | read-only, **admin only** | Whether the org holds the `whiteLabel` entitlement. Never present on a public payload — plan state is not public. |
| `logoUrl` / `faviconUrl` | read-only | Public paths of the uploaded brand assets, or absent. Derived from the file UIDs in `settings -> branding`; set by the asset endpoints below, never by PATCH. |

## Brand assets

Per-page logo and favicon (specs 2026-08-21-07, 2026-08-22-03). Uploads are
`multipart/form-data` with a single file part named after the slot.

The three knobs are stored in `status_pages.settings -> branding`, not in
columns of their own; `logoUrl` / `faviconUrl` / `hideBranding` are unchanged on
the wire.

The blobs are served from an unsigned public route authorized by the file's
**attachment topic** (`status-pages/<uid>/logo` or `/favicon`) and by the file
row still being live. Replacing or clearing an asset soft-deletes the file and
takes it offline immediately, and deleting the page reaps the whole
`status-pages/<uid>/` prefix.

**Disabling a page does NOT take its assets offline**, and neither does making
it `private` or `password`. That is a deliberate loosening: the URL embeds an
unguessable UUIDv4 and a brand logo is not a secret (on a password page it is
the image shown above the prompt). To un-publish a logo, clear it.

### POST /api/v1/orgs/:org/status-pages/:statusPageUid/logo
Upload the page logo (part name `logo`). PNG/JPEG/WebP/GIF/SVG, max 1 MB.
Auth: required

### DELETE /api/v1/orgs/:org/status-pages/:statusPageUid/logo
Clear the page logo. Auth: required

### POST /api/v1/orgs/:org/status-pages/:statusPageUid/favicon
Upload the page favicon (part name `favicon`). ICO/PNG/WebP/GIF/SVG, max 256 KB.
JPEG is deliberately not accepted for a favicon. Auth: required

### DELETE /api/v1/orgs/:org/status-pages/:statusPageUid/favicon
Clear the page favicon. Auth: required

### GET /pub/status-page-assets/:uid
Serve an uploaded asset. Auth: **public, unsigned**. `404` once the file is
replaced, cleared, or reaped with its page. Served with `nosniff`; SVG is served
as an attachment so it can never execute as a document on the origin.

This path and `/pub/assets/:uid` are the **same handler and the same check** —
`/pub/status-page-assets/` is the URL shape `logoUrl` / `faviconUrl` emit, kept
byte-identical because spec 2026-08-22-03 is a storage-and-authorization
refactor rather than a URL change.

## Sections

### GET /api/v1/orgs/:org/status-pages/:statusPageUid/sections
List sections of a status page. Auth: required

### POST /api/v1/orgs/:org/status-pages/:statusPageUid/sections
Create a section. Auth: required

### POST /api/v1/orgs/:org/status-pages/:statusPageUid/sections/reorder
Reorder the sections of a status page in one call (body carries the ordered
uid list). Auth: required

### GET /api/v1/orgs/:org/status-pages/:statusPageUid/sections/:sectionUid
Get a section. Auth: required

### PATCH /api/v1/orgs/:org/status-pages/:statusPageUid/sections/:sectionUid
Update a section. Auth: required

### DELETE /api/v1/orgs/:org/status-pages/:statusPageUid/sections/:sectionUid
Delete a section. Auth: required

## Resources

### GET /api/v1/orgs/:org/status-pages/:statusPageUid/sections/:sectionUid/resources
List resources in a section. Auth: required

### POST /api/v1/orgs/:org/status-pages/:statusPageUid/sections/:sectionUid/resources
Add a resource to a section. Auth: required

### POST /api/v1/orgs/:org/status-pages/:statusPageUid/sections/:sectionUid/resources/reorder
Reorder the resources within a section in one call. Auth: required

### PATCH /api/v1/orgs/:org/status-pages/:statusPageUid/sections/:sectionUid/resources/:resourceUid
Update a resource. Auth: required

### DELETE /api/v1/orgs/:org/status-pages/:statusPageUid/sections/:sectionUid/resources/:resourceUid
Remove a resource. Auth: required

## Subscribers

A subscription has a `channel`: `email`, `webhook` or `slack`.

**Email** subscription is **double opt-in**: anyone can request one from the
public status page, but nothing is delivered until the emailed confirmation
link is followed. Double opt-in is the primary anti-abuse control, which is why
the public subscribe route exists at all while listing and deleting are authed.

**Webhook and Slack** subscriptions are **operator-side only** (spec
2026-08-21-07). A visitor pasting an incoming-webhook URL has no verification
story, and the URL is itself a credential — so they are registered through the
authenticated route below and are created already confirmed. Public self-serve
stays email-only, and the public subscribe form says so.

The endpoint URL is treated with the same opacity as a subscriber email and
then some: it is stored **encrypted** (per-org DEK, `internal/crypto/credentials`)
and list responses return only a masked `endpoint` hint — never the real URL.

Webhook deliveries carry the `internal/servicesig` HMAC headers
(`X-SP-Signature: v1,<b64>`, `X-SP-Timestamp`, `X-SP-Key-Id: status-page-subscriber`)
signed with the subscription's own secret. After 5 CONSECUTIVE delivery
failures the subscription is disabled and a `statuspage.subscriber.disabled`
event is recorded, so an operator can see that deliveries stopped and why. One
success resets the counter.

### GET /api/v1/orgs/:org/status-pages/:statusPageUid/subscribers
List the subscribers of a status page. Auth: required, org **admin** (or owner).
A `viewer` or `user` member gets `403 FORBIDDEN`: the rows carry the email
addresses of third parties who subscribed on the public page.

Each row carries `channel`, the masked `endpoint` (endpoint channels only),
`failureCount` and `disabled`.

### POST /api/v1/orgs/:org/status-pages/:statusPageUid/subscribers
Request an email subscription. Auth: **public**. Body: `{ "email": "…" }`.
Sends a confirmation email; creates nothing deliverable until confirmed.
Returns `202`. A `channel` other than `email` is refused with
`VALIDATION_ERROR`.

### POST /api/v1/orgs/:org/status-pages/:statusPageUid/subscribers/endpoints
Register a webhook/Slack delivery. Auth: **required**. Body:
`{ "channel": "webhook" | "slack", "url": "https://…", "signingSecret": "…" }`.
The URL must be `https` and must not resolve to a loopback/private host; a
`slack` row must point at `hooks.slack.com`. Returns `201`.

`signingSecret` is optional. Supply your own when the receiver already verifies
a known secret; omit it and one is generated. **Either way the create response
carries it once**, as `data.signingSecret` — it is never stored in a readable
column and never returned again, so a receiver that loses it needs the
subscription re-created. Without that one-time disclosure the HMAC on every
delivery would be unverifiable, which is worse than not signing at all.

The separate path is not cosmetic. Both routes live on one chi mux, and chi
silently OVERWRITES a duplicate method+pattern instead of panicking — the two
handlers cannot share `…/subscribers`, or the last registration wins and the
other becomes unreachable. Pinned by `TestStatusSubscriberRoutesDoNotCollide`.

### DELETE /api/v1/orgs/:org/status-pages/:statusPageUid/subscribers/:uid
Remove a subscriber. Auth: required, `user` role or above.

### GET /api/v1/public/status-subscribers/confirm
Confirm a subscription from the emailed link (signed token). Auth: public

### GET /api/v1/public/status-subscribers/unsubscribe
Unsubscribe from the emailed link (signed token). Auth: public

## Status updates

Human-written incident/maintenance narrative published on the status page. All
require auth.

### GET /api/v1/orgs/:org/status-updates
List status updates.

### POST /api/v1/orgs/:org/status-updates
Create a status update (notifies confirmed subscribers).

### GET /api/v1/orgs/:org/status-updates/:uid
Get a status update.

### PATCH /api/v1/orgs/:org/status-updates/:uid
Update a status update. `sectionUid`, `checkUid`, `incidentUid` and `linkUrl` are
presence-aware nullable fields: an omitted key leaves the column untouched, an
explicit `null` clears it, and a non-empty value is validated (section belongs
to the update's status page, check is a resource of it) and set. `""` clears
`linkUrl` (browser inputs yield `""`, not `null`) but is a `VALIDATION_ERROR` for
the three UID fields — send `null` to clear those instead. Clearing `sectionUid`
never implicitly clears `checkUid`.

### DELETE /api/v1/orgs/:org/status-updates/:uid
Delete a status update.

## Public views

A disabled page, a `private` page, and a page that doesn't exist all return an
identical `NOT_FOUND` — none of these routes leak page existence.

A `password` page is different on purpose: it answers `401` with code
`STATUS_PAGE_LOCKED` on every read below (page, default page, summary, badge,
incidents, `feed.xml`, and the public subscribe) until the caller presents a
valid unlock cookie. Being knowable-but-locked is the whole point of the mode;
`private` remains the option for "pretend it does not exist".

### POST /api/v1/status-pages/:org/:slug/unlock
### POST /api/v1/status-pages/:org/unlock
Unlock a password-protected page (the second form targets the org's default
page). Auth: **public** — the password IS the credential. Body:
`{ "password": "…" }`.

On success: `204`, plus a `Set-Cookie: sp_unlock_<pageUid>` that is
**host-only** (no `Domain` attribute), `HttpOnly`, `SameSite=Lax`, `Secure` when
the request arrived over TLS, and valid for 12 hours. Host-only is what makes
it work on a custom domain without minting a cookie for `solidping.io`.

Wrong password: `401 STATUS_PAGE_LOCKED`. Attempts are rate-limited per
(client IP, page) — 10 per 5 minutes, then `429 RATE_LIMITED`.

The cookie is signed with a key derived from the stored password hash, so
**changing or clearing the password invalidates every outstanding unlock
immediately**, with no revocation list.

Already-confirmed subscribers of a password page keep receiving notifications:
only page *views* and the subscribe *form* are gated, never delivery.

### GET /api/v1/status-pages/:org
View the default status page for an organization. Auth: public. Same payload
shape as `GET /api/v1/status-pages/:org/:slug`, resolved to the org's default
page.

### GET /api/v1/status-pages/:org/:slug
View a specific status page by slug. Auth: public. Full payload: sections,
per-resource live status, and (when enabled) availability/response-time
history. Also carries `overallStatus` and `statusCounts` — the page-level
rollup computed server-side (see below). Sets `Cache-Control` per the shared
visibility rule described in **Caching on the public surface** below.

Both this route and the default-page route above accept `?include=` (spec
2026-09-22-07) to leave out one or both of the expensive optional sections —
on a 200-resource page the full payload runs ~3.2 MB uncompressed, almost all
of it `availability`/`responseTime` history a caller like the TV wallboard
never renders. Comma-separated, unordered, duplicates ignored; tokens
`availability` and `responseTime` (case-sensitive — they mirror the JSON field
names). Absent means both, byte-for-byte identical to a request with no
`include` at all — every pre-existing consumer's payload is unaffected.
`include=` (present, empty) means neither: a resource then carries no
`availability` key at all, and the page has no `overallAvailabilityPct`. An
unrecognized token is `400 VALIDATION_ERROR` naming it and the valid set. The
parameter can only **narrow** what the page's own `showAvailability` /
`showResponseTime` settings would already produce — those two response fields
keep describing the page's settings, not what was requested, so
`include=availability` on a page with `showAvailability=false` still omits
availability. Composes with `?kiosk=` in either order.

Each `responseTimeSeries[]` entry keeps `region` (the stored key: `eu-west`,
or `@<slug>` for a private location) and, when the region has a definition,
also carries `regionName` and `regionEmoji` (display label, resolved server-side
for cloud and private regions; omitted for an unknown key or an empty name, and
nothing else about the region is exposed). status0 shows `<emoji> <name>`, else
the slug. A private location is renamed from its edit page in the dashboard
(`PATCH /api/v1/orgs/{org}/private-regions/{slug}` with `name` / `emoji`).

Each `responseTimeSeries[].points[]` entry carries, alongside `time`,
`durationP95` and the probe's own `status`, the **availability** of the slice
it covers (spec 2026-08-26-10): `availabilityPct` (null when the row has no
countable probe — no data is not 100%), `totalChecks`, `successfulChecks`, and
`availabilityStatus` in `up|degraded|down|noData`. The status is resolved
server-side against the page's own `availabilityThresholds` with the shared
classifier (`uptimebar.Classify`, small-bucket guard included), so the strip
under the response-time chart and the availability bar above it can never paint
the same numbers differently. Lifecycle markers and abandoned attempts are
excluded from both numerator and denominator; warning counts as up; maintenance
probes count like any other.

### GET /api/v1/status-pages/:org/:slug/summary
Lightweight "is it up?" companion to the full view above. Auth: public. Same
visibility gate, and the rollup comes from the exact same live data via the
shared `RollupPageStatus` helper, so it can never disagree with the full view
or the SVG badge. Sets `Cache-Control` per the shared visibility rule
(**Caching on the public surface**, below).

```json
{
  "status": "operational",
  "counts": { "operational": 12, "degraded": 1, "down": 0, "maintenance": 0, "unknown": 0 },
  "page": { "name": "SolidPing", "slug": "main", "url": "https://status.example.com/" },
  "generatedAt": "2026-08-08T12:00:00Z"
}
```

`status` is one of `operational | degraded | down | maintenance | unknown`.
`page.url` is the canonical public URL: the verified custom domain when
active, otherwise the absolute `/s/{org}/{slug}` URL derived from the
request host.

`overallAvailabilityPct` is also present — omitted above because it is omitted
whenever the page hides availability or nothing has reported. It is the same
page-level mean the full view carries, computed by `summaryAvailability` from
the same enrichment with response time forced off, so the two surfaces cannot
disagree about it. It is **not** free: it costs the same per-bucket
availability query the full page view pays, which is why the SVG badge (the
hottest caller of this method, and one with nowhere to put a percentage) asks
for the summary without it.

This is the endpoint the TV wallboard reads the number from (spec
2026-09-22-08). The board narrows its page read to `include=` and polls this
one every 5 minutes instead, because the number is a 7- or 90-day mean that
cannot move between two 30-second polls. That makes the wallboard three public
reads on one visibility gate: this one, the page view, and the public incident
history — the last of which is what the board now paints from first.

### Caching on the public surface

Every public read of a status page — the page view, the summary, the SVG
badge, the public incident history, the Atom feed and both status0 SPA shells
(path-based and custom-domain) — derives its `Cache-Control` from one helper,
`internal/statuspagecache`:

| page visibility | `Cache-Control` |
|---|---|
| `public` | `public, max-age=60, stale-while-revalidate=30` (`max-age=300` on the feed) |
| `password` | `private, no-store` |
| `private` | `private, no-store` |
| 401 / 404 answers | `private, no-store` |

Anything that is not exactly `public` is gated, so a visibility added later
arrives locked rather than world-cacheable. **An unlock cookie does not make a
page cacheable**: it authorizes that visitor, not the CDN or corporate proxy in
front of them, so an unlocked `password` page is still `private, no-store`.
The gated 401/404 stops a shared cache from turning the public surface's error
replies into a map of which pages exist.

`Vary` differs between the two branches, on purpose:

- **public** → `Vary: X-Forwarded-Proto` only. That header genuinely changes the
  body (the summary's absolute `page.url` and the shell's `og:url` take their
  scheme from it). `Cookie` is deliberately **not** listed: a public page's body
  does not depend on any cookie, and Cloudflare, Fastly and Varnish all refuse
  to cache a response carrying `Vary: Cookie` — listing it would quietly undo
  the shared-cache win this change exists to buy. `Vary` is also the wrong tool
  for a `public → password` flip: it does not invalidate anything at the origin,
  so what bounds that window is `max-age`, not `Vary`.
- **gated** → `Vary: Cookie, X-Forwarded-Proto`, where the unlock cookie really
  does decide whether the page renders or 401s. Belt and braces next to
  `no-store`, but the two travel together so relaxing the directive later cannot
  silently drop it.

`Accept-Language` is absent from both: a page renders in the language stored on
the page row, not the one the browser asks for.

The path-based shell (`/s/...`) is the one surface that stays
unconditionally public, and it is safe: `status0MetaForPath`
resolves the page **without** installing the request's unlock grant, so
`statuspagelock.Allows` denies by default and a gated page's name or
description is never injected into it. Its custom-domain twin injects
unconditionally — there the host *is* the page — so that one follows visibility.

`stale-while-revalidate=30` (spec 2026-09-22-09) lets a browser or CDN answer
an EXPIRED entry immediately and refresh it in the background. It is on the
public branch only: a grace window for serving a stored body is meaningless next
to `no-store`, and a mixed message is something a proxy resolves in its own
favour. Worst case for a reader polling every 30 s, the page they look at is
about 90 s old instead of 60 s in the unlucky alignment — inside what the
wallboard's own stale indicator tolerates, and what it buys is that the reader
whose copy expired one second before the incident spike does not block on a cold
origin render.

Deliberately out of scope: `ETag`/conditional requests (revalidation would
still have to compute the body to hash it).

### The server-side view memo

The HTTP directives above bound how stale a READER's copy may be. They say
nothing about how often the server recomputes, and before spec 2026-09-22-09 the
answer was "every request": two wallboards, a README badge and a customer
refreshing were four independent recomputations of one answer, queueing on the
same connection pool.

`statuspages.Service` now memoizes the computed view in process
(`internal/handlers/statuspages/memo.go`):

| product | key | shared by |
|---|---|---|
| `StatusPageResponse` | page UID + the `include` set (`ViewOptions`) | the slug route and the default-page route |
| `StatusPageSummary` | page UID + `withAvailability` | the summary endpoint (`true`) and the SVG badge (`false`) |

- **TTL: 15 seconds**, `statuspagecache.PageMemoTTL`, declared next to
  `PageMaxAge` so the two freshness numbers cannot drift apart. A quarter of the
  60 s the directive already promises, so the memo adds no staleness a reader
  could notice.
- **The value is the computed struct**, not encoded bytes: building the answer is
  the expensive part, encoding it is milliseconds, and the struct is what lets
  four entry points share one computation. It is handed to every caller inside
  the window, so a caller must treat it as read-only.
- **Concurrent misses collapse** through `singleflight`, keyed identically. Fifty
  readers arriving on a cold page cost one computation — which is the load shape
  of an incident. An erroring computation is not stored and does not poison the
  key.
- **Bounds**: lazy expiry on read plus a sweep (oldest first) on insert above 256
  entries. No configuration knob: how stale a status page may be is a product
  decision.
- **Check status flips are NOT invalidation events.** There are thousands a
  minute on a large installation, and the reader is already inside the 60 s
  contract.

#### Gate first, always

The access gate — `GetOrganizationBySlug`, `GetStatusPageBySlug`,
`publicAccessError` (visibility, unlock cookie, kiosk token) and the selector
backstop `maybeReconcileOnView` — runs on **every** request, **before** the memo
is consulted. `Service.resolveAndGate` exists to make that order impossible to
skip, and nothing that can deny a request may live inside a memoized closure.

A `password` page's body is the same for everybody who typed the password, so
sharing it in process is safe. What must never happen is answering somebody who
did not, and the ordering is the only thing that prevents it — so
`TestPageMemo_GateRunsBeforeTheMemo` warms the memo through an unlocked request
and then requires the un-cookied one to 401 with zero queries past the page
lookup. Consulting the memo before the gate makes that test fail.

Anything request-derived stays out: `publicPageURL` (scheme and host) is
assembled in the handler.

#### Invalidation

Every write that changes a page's public body evicts that page's entries — both
products, every key variant. It is enforced structurally rather than remembered:

- **Inside `statuspages`**, no code may call `s.db.{Create,Update,Delete,Reorder}StatusPage…`
  directly. Every such write goes through a choke-point wrapper in
  `memo_writes.go` that performs the write and then evicts the page it was told
  it changed, and `TestPageMemoWrites_NoDirectStatusPageWrites` parses the
  package and fails, naming the function, if one reaches past them. A write path
  therefore cannot exist without naming the page whose body it changed.
  A body-neutral write opts out loudly, with `WritePathNoPublicChange` — today
  only kiosk-token mint and revoke, whose `HasKioskToken` never reaches a public
  payload.
- **`incidentpublications`** does the same thing for its own row writes
  (`createPublicationRow` / `updatePublicationRow` / `softDeletePublicationRow` /
  `createPageStatusUpdate`), with the notify-budget counter deliberately writing
  through `s.db`: nothing public renders it.
- **The other packages** (`statuspageassets`, `statusupdates`) reach the memo
  through a `PageMemoInvalidator` interface injected in `server.go` next to
  `SetPublicIncidentProvider`, so the compile-time dependency still points one
  way.

`statuspages.PageMemoWritePaths` remains the declared list of write paths, now
covering the page/section/component CRUD, the four selector-materialization
writes, the three custom-domain writes, `clearDefaultStatusPage`, the asset
upload/clear, the publication paths (manual, auto-publish, auto-resolve, reopen)
and the status-update writes. Two tests guard it: an end-to-end one that warms,
writes and asserts the next read recomputed, and one that parses each row's named
function and fails when the eviction is gone — which is what catches a refactor in
another package.

The choke points exist because the table alone was not enough.
`clearDefaultStatusPage` — which demotes the page that WAS the default when
another is promoted, changing a second page's public `isDefault` that the caller
never named — was missed by the table and shipped a bug: a reader of the demoted
page kept being told it was the default for up to the TTL. That write path could
not exist today.

Not covered, knowingly, all three bounded by the 15 s TTL rather than being
leaks:

1. A **direct database edit**, which no eviction could have known about.
2. The **custom-domain verification sweep**
   (`jobs/jobtypes/job_custom_domain_verify.go`), which writes through
   `DBService` and holds no handle on the status-pages service.
3. A **second process** — the memo is per process, so several API replicas each
   warm and evict independently. Within one process there is exactly one memo:
   the MCP surface builds its own `statuspages.Service`, and `server.go` points it
   at the HTTP server's memo (`SharePageMemo`), so an MCP write tool evicts the
   map the public page actually reads.

Kiosk-token rotation, unlock-cookie changes and organisation renames change no
body and evict nothing — the key is the page UID, not the slug.

Metrics: `solidping_statuspage_memo_hits_total`,
`_misses_total` and `_singleflight_shared_total`, labelled by product. Misses are
counted per caller, so a collapsed herd reads as many misses and one
computation.

The memo is **per process** — one per process, shared by the HTTP and MCP
services. Several API replicas each warm independently, which is fine at 15 s;
there is no cross-replica cache and nothing authenticated is memoized.

### GET /api/v1/status-pages/:org/:slug/badge
SVG badge (shields.io style) for the page's overall status — the static,
script-free sibling of the JS embed widget, for contexts like GitHub READMEs
where scripts can't run. Auth: public. Same visibility gate as the summary
above, and reuses the same `RollupPageStatus` rollup, so it can never disagree
with the summary or the full view. Reuses the per-check badges' SVG renderer
(`internal/handlers/badges`). Sets `Content-Type: image/svg+xml` and
`Cache-Control` per the shared visibility rule (**Caching on the public
surface**, below).

Query params (same bounds as the per-check badge endpoint):
- `label` — left-side text, default the page name.
- `style` — `flat` (default) or `flat-square`.
- `minWidth` — minimum badge width in px, 0-800.
- `width` — badge width in px, 60-800 (the page badge has no bar/graph rows,
  so this behaves the same as `minWidth` — whichever is larger wins).

Right-side text/color from the rollup status: `operational` → green,
`degraded` → yellow, `down` → red, `maintenance` → blue, `unknown` → gray.
English text in v1; localization out of scope.

### GET /embed/v1/widget.js
The embeddable live status widget (spec 2026-08-08-08) — a self-contained
vanilla-JS IIFE customers paste onto their own sites:

```html
<script async src="https://<host>/embed/v1/widget.js" data-page="org/slug"></script>
```

Auth: public. Served from the embedded status0 build
(`status0res/embed/v1/widget.js`, emitted by web/status0's `build:widget`
script) with `Content-Type: application/javascript; charset=utf-8` and
`Cache-Control: public, max-age=3600`.

**`/embed/v1/` is a frozen public contract.** Once a customer has pasted the
snippet the URL and its behavior can never change; a behavior change ships as
`/embed/v2/widget.js`. Keep the v1 attribute surface minimal.

Attributes: `data-page` (required, `org/slug`), `data-mode`
(`inline` | `floating`), `data-position` (`bottom-right` | `bottom-left`,
floating only), `data-theme` (`light` | `dark` | `auto`), and per-state label
overrides `data-label-operational|degraded|down|maintenance|unknown`.

The widget polls the summary endpoint above every 60 s with an uncredentialed
`fetch` (wildcard CORS allows it; credentials would be rejected anyway) and
renders into a shadow root. A failed fetch or a 404 renders nothing. All text
reaches the DOM via `textContent` and `page.url` is scheme-validated to
http(s) before becoming an `href` — this code runs on third-party pages, so
those two invariants are guarded by
`server/internal/app/embed_widget_test.go` and
`web/status0/e2e/embed-widget.spec.ts`.

### GET /api/v1/status-pages/:org/:slug/feed.xml
RSS/Atom feed of the page's status updates. Auth: public
