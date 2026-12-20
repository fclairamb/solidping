---
model: opus
effort: low
---

# Redact the status-page kiosk token from the URLs sent to Sentry

## Problem

Found by the security scan of 2026-12-11 (finding N2).

Severity: Low. No attacker action is needed: the token leaks whenever a TV-mode request fails. Whoever can read the instance's Sentry project can then unlock the page.

- A kiosk token is a long-lived bearer credential: it opens one password-protected or members-only status page (spec of `statuspagekiosk`, `server/internal/statuspagekiosk/statuspagekiosk.go:1-57`).
- The database keeps only its hash (`KioskTokenHash`), so the TV's URL is the only plaintext copy.
- It travels as a query parameter. status0's TV route reads `?kiosk=` once and strips it from the address bar (`web/status0/src/components/tv/tv-route.tsx:88`). But every API poll it makes then carries the token again as `?kiosk=<token>` (`web/status0/src/api/hooks.ts:478-619`). The server reads it there with `req.URL.Query().Get(QueryParam)` (`statuspagekiosk.go:125`).
- `SentryMiddleware` attaches the whole request to the scope (`server/internal/middleware/sentry.go:34`, `hub.Scope().SetRequest(req)`). So a 5xx on any of those polls produces an event with the URL and query string.
- `scrubSentryEvent` (`server/internal/app/sentry_scrub.go:26-43`) redacts only the names in `scrub.credentialParams` (`server/internal/scrub/scrub.go:24-32`): `access_token`, `refresh_token`, `token`, `code`, `state`, `temptoken`, `id_token`. `kiosk` is not in the list, so the token reaches the error tracker in clear. The TS mirror `CREDENTIAL_QUERY_PARAMS` (`web/dash0/src/lib/analytics-redaction.ts:54-62`) has the same gap.
- Impact: the Sentry copy outlives a token rotation only until the admin regenerates it. Until then, anyone with access to the Sentry project can view a page its owner restricted.

## Proposal

1. Add `"kiosk"` to `credentialParams` in `server/internal/scrub/scrub.go`, with a comment naming `statuspagekiosk.QueryParam`.
2. Add `"kiosk"` to `CREDENTIAL_QUERY_PARAMS` in `web/dash0/src/lib/analytics-redaction.ts`. Its doc comment says it mirrors the Go list.
3. Pin the two together:
   - in Go, a test that asserts `scrub.Query("kiosk=x")` is redacted, referencing `statuspagekiosk.QueryParam` (so a rename of the parameter breaks the test, not the redaction);
   - a comment in each list pointing at the other.

## Tests

- `server/internal/scrub/scrub_test.go`:
  - **Regression:** `Query("kiosk=abc&theme=dark")` returns the `kiosk` value replaced by `scrub.Filtered` and `theme=dark` untouched. Fails before the fix. Same through `URL("https://status.acme.com/api/v1/...?...kiosk=abc")`.
  - **Positive control:** a parameter that is not a credential (`kioskMode=1`, `theme=dark`) is left unchanged, and the existing `token` case still redacts.
- `server/internal/app/sentry_scrub_test.go` (or the existing scrub-hook test): a `sentry.Event` whose `Request.QueryString` and `Request.URL` carry `kiosk=` comes out of `scrubSentryEvent` without the value.
- `web/dash0/src/lib/analytics-redaction.test.ts`: `redactUrl` on a URL with `?kiosk=abc` returns `kiosk=REDACTED`. Control: `?page=2` is unchanged.

## To verify

- Any other sink that records full request URLs (OpenTelemetry spans when `SP_OTEL_ENABLED`, the access log) also gets the query. The scan saw the access log record `URL.Path` only. If a span attribute carries the query, route it through `scrub.Query` too.
