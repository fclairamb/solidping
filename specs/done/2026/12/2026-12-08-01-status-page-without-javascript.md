# Status pages without JavaScript

Issue #1296.

## Problem
status0 is a single-page app: with JavaScript off, a visitor of a public status
page sees a blank page. The people who read a status page are the operator's
customers, and some of them browse with JavaScript off (Tor, locked-down
browsers, text browsers). The same complaint is common about other monitors.

## Decision (Florent, 2026-12-08, on the issue)
- Status pages only. The dashboard keeps requiring JavaScript.
- An experiment: build it, measure how many visitors see it, and let that usage
  decide whether it stays.

## Behaviour
- The server already rewrites the status0 shell per page (title, Open Graph).
  It now also renders, inside `<noscript>`, a plain HTML snapshot of the page:
  name, description, logo, overall status with the page uptime, every section
  with each resource, its current status, its uptime percentage and its uptime
  bar (one green, amber, red or gray box per bucket of the page's history
  period, with a native tooltip giving the date and the percentage), active
  incidents with their latest update, ongoing and
  upcoming maintenance, the Atom feed link (unless subscriptions are hidden) and
  "Powered by SolidPing" (unless white-labelled).
- A `<meta http-equiv="refresh" content="60">`, also inside `<noscript>`,
  reloads the snapshot every minute.
- With JavaScript on, both blocks are ignored: the SPA is unchanged.
- Only an enabled `public` page gets a snapshot. A password, private or
  disabled page keeps the bare shell, on `/s/` and on a custom domain.
- Labels come from the status0 locales, in the page's configured language (en,
  fr, de, es, zh, else English). Not from Accept-Language: the shell is
  shared-cacheable per URL.
- No extra query for a JavaScript visitor: the shell now reads the page with
  `availability,responseTime`, the exact options status0's prefetch asks for
  next, so both share one memo entry.
- Uptime percentages and boxes follow the page's "show availability" setting.

## Measurement
- The snapshot loads `GET /api/v1/status-pages/:org/:slug/nojs.gif`, a 1x1 GIF
  only a browser without JavaScript fetches. A readable page captures the
  PostHog event `status_page_viewed_without_js` (org UID only). The answer is
  the same GIF for any page.
- The pixel is cacheable for an hour (`private`), so the minute refresh does
  not count one visitor sixty times.
- `solidping_http_requests_total` by route gives the comparison: the pixel
  route against the status page reads.

## Out of scope
Response-time charts, past incidents, the subscribe form,
TV mode, the page theme and custom CSS.
