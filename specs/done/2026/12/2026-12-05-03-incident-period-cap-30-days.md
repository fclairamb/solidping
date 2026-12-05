---
model: sonnet
effort: low
pr: batch
automerge: false
---

# A check's confirmation period cannot exceed 1 day

## Problem

Issue #1263 (point 2) asks for a way to stop a check from opening incidents. The answer given there: set a very long confirmation period. A check that has been failing for a week or a month still deserves an incident (fix it or delete it), and the clock resets on the first success, so a check that fails a few times a day never opens one.

That workaround is not possible today. `confirmationPeriodSeconds` and `recoveryPeriodSeconds` are capped at 86400 seconds (`MaxIncidentPeriodSeconds`, `server/internal/handlers/checks/service.go:249`). The API refuses anything above with `must be between 0 and 86400 seconds (one day)` (`service.go:243`).

## Proposal

Raise the cap to 30 days (2592000 seconds) for both periods. One constant, no new field.

1. `server/internal/handlers/checks/service.go:240-249`: `MaxIncidentPeriodSeconds = 30 * 86400`. Update the error message (`must be between 0 and 2592000 seconds (30 days)`) and the comment above it.
2. `server/internal/handlers/checks/service.go:99`, `validate.go:87` and `validate.go:327`: comments already name the constant, check they still read right.
3. `server/internal/mcp/tools_checks.go:248,253,370,374`: the four tool descriptions say `Range 0–86400 (one day)`. Say `0–2592000 (30 days)`.
4. `server/internal/app/openapi/openapi.yaml`: update any `maximum: 86400` or "one day" on `confirmationPeriodSeconds` / `recoveryPeriodSeconds`.
5. `server/internal/handlers/checks/importers/converter.go:267-276` clamps imported values to the constant: no code change, but `importers/mapping.md:24` quotes `86400`.
6. `web/dash0/src/components/shared/check-form.tsx:936-940,1644-1648`: the two period inputs. If the form validates or hints a maximum, raise it. A week or a month must be easy to enter (the form already has days/weeks helpers at `check-form.tsx:235-242`).
7. Docs: `web/docs/docs/features/incidents.md:241` and `web/docs/docs/configuration/notifications.md:1290` say "0 to 86400 seconds". Add one sentence in `features/incidents.md`: a long confirmation period (a week, a month) is the way to keep a noisy, low-stakes check from opening incidents.
8. `CHANGELOG.md` per `wiki/conventions/changelog.md`.

## Tests

- `server/internal/handlers/checks` (validation tests, next to `errors_internal_test.go`): 2592000 is accepted for both periods, 2592001 and -1 are refused with `INVALID_INCIDENT_PERIOD`, 86401 is now accepted.
- Importers test: a foreign value above 30 days is clamped to 2592000 and reported.
- Incident pipeline test: a check with a 7-day confirmation period that fails for 6 days opens no incident, opens one after 7 days, and a single success in between resets the clock.

## To verify

- How the dash0 form enters these periods (raw seconds or value + unit) and whether it enforces a maximum client-side.
- Whether anything else assumes the confirmation period is at most a day (stale detection, `first_failure_at` cleanup, the confirmation-hold job).
