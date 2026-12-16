# Test Endpoints & Static Routes

## Test Endpoints (Development Only)

`GET /api/v1/fake` is the one route in this section that is always
available — it is intentional, documented product surface (see
`specs/done/2026/01/2026-01-02-fake-api.md`) with live dashboard callers, not
a dev-only leftover. It is unauthenticated by design, so its `delay` /
`slowResponse` params are capped (5000ms) and it carries its own strict
per-IP rate limit (see `server/internal/app/server.go`).

### GET /api/v1/fake
Fake API endpoint for testing. Auth: public (always available, rate-limited)

Two bounds on this endpoint exist because it is public and unauthenticated,
and both reject with `400` rather than clamping:

- **`slowResponse=<iterations>,<bytes>,<delay>`** — `iterations` ≤ 100,
  `delay` ≤ 5000 ms, and (spec 2026-09-15-05) `bytes` ≤ **64 KiB** per chunk
  with `iterations × bytes` ≤ **1 MiB** in total. The chunk is allocated once
  per iteration, so an unbounded `bytes` was a one-request OOM against the
  instance.
- **`redirectTo=<target>`** — only a relative path (`/path`, never `//host`)
  or an absolute URL whose scheme and host match the request's own origin.
  `/fake` lives on the production domain, so an arbitrary target would make it
  an open redirect; redirect-following checks are exercised against this same
  host.

Every other endpoint below is only available when `SP_RUNMODE=test` — outside
test mode they 404, same as any unregistered route.

### POST /api/v1/test/jobs
Create a test email job. Auth: public (test mode only)

### GET /api/v1/test/state-entries
List internal state entries. Auth: public (test mode only)

### POST /api/v1/test/checks/bulk
Bulk-create checks for testing. Auth: public (test mode only)

### POST /api/v1/test/checks/samples
Create checks carrying a given first-boot sample state, for the E2E of the
dashboard's sample rows (spec 2026-12-16-21). Auth: public (test mode only)

```json
{
  "org": "default",
  "samples": [
    {"slug": "http-acme", "name": "Acme", "type": "http",
     "config": {"url": "https://acme.com"}, "sampleState": "unavailable",
     "error": "dial tcp: lookup acme.com: no such host"}
  ]
}
```

`org` defaults to `test`. `sampleState` is `pending`, `ok` or `unavailable`;
an `unavailable` sample is created disabled with one failing raw result whose
`output.error` is `error`, so it never runs; a `pending` or `ok` one is enabled
and runs like any check. Answers `201` with
`{"data": [{"uid", "slug", "sampleState", "enabled"}]}`.

### DELETE /api/v1/test/checks/bulk
Bulk-delete checks for testing. Auth: public (test mode only)

### POST /api/v1/test/generate-data
Generate synthetic monitoring data. Auth: public (test mode only)

### DELETE /api/v1/test/checks/all
Delete all checks. Auth: public (test mode only)

### POST /api/v1/test/users
Create a user directly, bypassing registration and email confirmation, so E2E
suites can seed accounts. Auth: public (test mode only)

## Static & catch-all routes

### GET /d
### GET /d/*path
The embedded dashboard SPA. Auth: public (the SPA authenticates itself against
the API).

### GET /s
### GET /s/*path
The embedded public status-page SPA. Auth: public.

### GET /dash0, /dash0/*path
### GET /status0, /status0/*path
The prefixes the two SPAs were mounted at before spec 2026-09-09-01. Each
answers `301 Moved Permanently` onto the matching `/d` / `/s` path, with the
remaining path and the query string preserved verbatim. **Permanent, no
sunset** — emails sent long ago, bookmarks, chat messages and search-engine
indexes all still point here. `redirectRenamedOrgSPA` runs *after* this hop, so
a URL carrying both a retired prefix and a renamed org slug costs two hops, one
per concern. Auth: public.

### GET /docs
### GET /docs/*path
Permanent redirect (301) to the documentation site: `/docs/<page>` goes to
`https://<server.docs_host>/<page>` (default `docs.solidping.io`), query string
kept. The documentation is a separate static site, no longer in the binary.
404 when `server.docs_host` is empty or when the request arrived on the docs
host itself (no redirect loop). Auth: public.

### GET /llms.txt
### GET /llms-full.txt
Permanent redirect to the `docusaurus-plugin-llms`-generated manifests at the
root of the documentation site (`https://<server.docs_host>/llms.txt`). 404 when
`server.docs_host` is empty. Auth: public.

### GET /openapi
Interactive OpenAPI (Swagger) explorer. Auth: public

### GET /openapi.yaml
Raw OpenAPI schema definition. Auth: public

### GET /metrics
Prometheus metrics. Gated by `SP_PROMETHEUS_ENABLED` (default true; `false`
always 404s) AND a bearer scrape token (`SP_METRICS_SCRAPE_TOKEN` /
`metrics.scrape_token` system parameter, spec 2026-09-25-25): unset means
404, same as disabled; set means `Authorization: Bearer <token>` is required
or the request gets 401. Auth: bearer token (scrape-only, not a user
session)

### GET /*path
Catch-all. `/` redirects (`302`) to `/d/`; the configured `SP_REDIRECTS` dev
proxy rules are applied; anything else answers a plain **HTML 404**. There is
no longer an SPA shell behind this route — the legacy `web/dash` app that used
to render for every unmatched URL was retired in spec 2026-09-09-01. Auth:
public

### OPTIONS /api/v1/*path
CORS preflight no-op. Auth: public
