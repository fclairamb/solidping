---
model: sonnet
effort: medium
pr: vendor-status-uptime-com
automerge: false
---

# vendor-status accepts any `provider` and only reports an unsupported page at the first run

Source: discussion #953. Depends on `2026-11-28-03-vendor-status-uptime-com`.

## Problem

1. `provider` is the slug of the built-in vendor catalog and is informational only
   (`server/internal/checkers/checkvendorstatus/config/config.go:29`). Validation
   accepts any value (`config/validate.go:21`, `ValidateSpec`): a user who writes
   `provider: uptime.com` to select a page host gets "valid", and nothing tells
   them the field does not do that.
2. A URL that is no supported status page is also "valid". The user only learns it
   when the first run ends in error.

## Proposal

1. `ValidateSpec` (`config/validate.go:21`): when `provider` is set and
   `catalog.Find` does not know it, return a config error on `provider`:
   "unknown catalog vendor; omit it for a page that is not in the catalog (the page
   format is set with `format`)". Validation runs on create and update only, so
   stored checks keep running.
2. `SchemaNotes` (`config/config.go`): say that `provider` is a catalog slug and
   does not select the page format. Regenerate the schema.
3. Unsupported page at creation, without a network call in `Validate`:
   the components lookup (`server/internal/handlers/checktypes/handler.go:93`)
   already fetches the page. When detection finds neither format it answers a
   `VALIDATION_ERROR` with "not a supported status page (Statuspage v2 or
   Uptime.com)", and the form
   (`web/dash0/src/components/checks/form/types/vendor-status.tsx`) shows it under
   the URL field (with a `data-testid`) instead of an empty component list.
   Creation through the API stays possible; the first run reports the same message.
4. Docs: `web/docs/docs/features/check-types.md`, `CHANGELOG.md`.

## Tests

- `config/validate_test.go`: unknown `provider` rejected with the field name;
  a catalog slug accepted; empty `provider` accepted.
- `handlers/checktypes`: lookup on a page of neither format → 400
  `VALIDATION_ERROR`; on a supported page → 200 (positive control).
- dash0 Playwright (`web/dash0/e2e/`): the form shows the unsupported-page message
  for such a URL and the component list for a supported one.

## To verify

- What the components lookup answers today for an unreadable page (status code and
  code), to keep one error shape.
- Whether an import/sync path writes `provider` values that are not catalog slugs
  (they would start failing on update).

## Open questions

- Should an unknown `provider` be an error or only dropped silently? Recommended:
  an error, since silently accepting it is what misled the reporter.

## Resolved open questions

- An unknown `provider` is a validation error, not silently dropped: silently accepting it is what misled the reporter. (autopilot: recommended answer)
