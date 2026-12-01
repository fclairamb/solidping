---
model: opus
effort: medium
---

# Cap the `labels` and `type` list filters of the checks and labels endpoints

## Problem

Found by the security scan of 2026-12-01 (finding BC2).

Severity: Medium. Who can trigger it: any org member, viewer included (all are GET routes under the org chain). On SaaS anyone, with an org of their own.

- `server/internal/handlers/checks/handler.go:258` (`ParseLabelsFilter`), and its two inline copies at `handler.go:330` (list checks) and `handler.go:781`, split the `labels` query parameter into a map with no cap on the number of pairs.
- `server/internal/db/postgres/postgres.go:2203` and the SQLite twin (`applyChecksFilter`) emit one `uid IN (SELECT … FROM check_labels … JOIN labels …)` subquery per pair. A request line near Go's 1 MB header budget carries tens of thousands of distinct pairs, so one request builds a statement with tens of thousands of subqueries, planned and run twice by `ListChecks` (rows + count).
- `server/internal/handlers/labels/handler.go:86` (`parseSelectionFilter`, new in b5b2563b / #1133) feeds the same uncapped map, plus the uncapped `type` list (`ParseTypeFilter`, `checks/handler.go:252`), into the label key/value count queries, adding more filtered statements per request.

A few concurrent requests tie up database CPU, planner memory and pool connections for every tenant. Same class as the fixed AE1 and AG1 (`checkUid` lists capped by `server/internal/checkfilter`) and the `q` cap. The codebase already treats more than 10 label pairs as excessive for status page selectors (`SectionSelectorMaxLabels`).

## Proposal

1. `server/internal/checkfilter`: add `MaxLabelPairs` (recommended 20) and `MaxTypes` (recommended 50, above the number of check types), with helpers that refuse a raw parameter over the cap by counting commas before splitting, like the `checkUid` cap does.
2. `server/internal/handlers/checks/handler.go`: make `ParseLabelsFilter` and `ParseTypeFilter` return an error over the cap, replace the inline copies at `:330` and `:781` with `ParseLabelsFilter`, and answer `400 VALIDATION_ERROR` naming the parameter.
3. `server/internal/handlers/labels/handler.go` `parseSelectionFilter`: propagate the same errors as `400 VALIDATION_ERROR`.
4. `server/internal/mcp/tools_checks.go:106` (`parseLabelsArg`): apply the same `MaxLabelPairs` cap.
5. Document the caps in `server/internal/app/openapi/openapi.yaml` for the `labels` and `type` parameters.

## Tests

- `handlers/checks`: `GET /checks?labels=` with `MaxLabelPairs + 1` distinct pairs answers 400 `VALIDATION_ERROR`; fails before the fix (200). Positive control: exactly `MaxLabelPairs` pairs answers 200 and filters as before.
- `handlers/labels`: the same two cases on the label counts endpoint, and a `type` list over `MaxTypes` refused.
- `mcp`: `list_checks` with too many labels returns a tool error; a small map still works.
