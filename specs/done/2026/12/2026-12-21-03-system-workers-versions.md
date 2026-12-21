---
model: sonnet
effort: high
pr: batch
automerge: false
---

# Show the version of every worker, built-in nodes included, in the API and the dashboard

## Problem
Every worker records its version in the `workers` table, the in-process (built-in) check workers of each server node included (`server/internal/checkworker/worker.go:654-664`). The server already gates on these versions (`server/internal/app/org_param_seal_gate.go:42-53`, `master_key.go`). But no API or UI lists the built-in workers:

- Only agents are listed: `GET /api/v1/orgs/{org}/agents` (`server/internal/app/server.go:1469`, `ListAgents` at `server/internal/handlers/agents/handler.go:139`) and `GET /api/v1/system/agents` (`server/internal/app/server.go:1987`, `ListAllAgents` at `handler.go:148-151`).
- Neither is declared in `server/internal/app/openapi/openapi.yaml`.
- `GET /api/mgmt/version` only reports the node that answered.

An operator cannot tell which version each server node runs during a rolling upgrade.

## Proposal
1. **API**: add `GET /api/v1/system/workers` in the `systemActions` group (`server/internal/app/server.go:1946-1948`, `RequireSuperAdmin`). It returns `{ "data": [...] }` with every live worker:
   - `uid`, `kind` (`builtin` | `system-agent` | `org-agent`), `org` (slug, org agents only), `name`/`slug`, `region`
   - `version`, `versionPinned`, `imageVersion`, `versionSupported`, `minVersion`
   - `lastSeenAt`, `online`
   
   Reuse the version fields `ListAllAgents` already computes (`handler.go:148+`) so agents and built-in rows are judged the same way.
2. **Remove `GET /api/v1/system/agents`** (`server.go:1987`, `ListAllAgents`). Its callers are all in the repo: dash0 `useAllAgents` (`web/dash0/src/api/hooks.ts:8968-8976`), the handler tests (`server/internal/handlers/agents/handler_test.go`) and the comment in `server/internal/handlers/checks/region_migration_handler.go:26` (update it). Regenerate `server/pkg/client/client_generated.go` if it carries the route.
3. **Keep `GET /api/v1/orgs/{org}/agents`** unchanged: it is the org admins' private locations view, and built-in workers do not belong in an org view.
4. **OpenAPI**: declare `GET /api/v1/system/workers` and the existing `GET`/`PATCH`/`DELETE /api/v1/orgs/{org}/agents` routes in `openapi.yaml`, and drop them from the undocumented-routes allowlist (see To verify).
5. **Dashboard**: rename Server → Agents (`web/dash0/src/routes/orgs/$org/server.agents.tsx`) to Server → Workers (`server.workers.tsx`), fed by a `useSystemWorkers` hook replacing `useAllAgents`:
   - a Kind column;
   - the existing `AgentVersionCell` version column, so the outdated / unsupported / pinned badges apply to built-in nodes too;
   - agent-only row actions stay on agent rows only;
   - usable on mobile; `data-testid` on rows and the kind cell;
   - update the server nav entry and i18n keys.
   The private locations page is unchanged.
6. **Docs**: a `web/docs/docs/` page for the Workers view (what each kind means, how to read the version badges), with "Since" the next release. Do not name an unreleased version.
7. `CHANGELOG.md` entry per `wiki/conventions/changelog.md`, noting the removal of `GET /api/v1/system/agents`.

## Tests
- `server/internal/handlers/agents/handler_test.go` (or a new handler package test):
  - superadmin gets one row per kind (`builtin`, `system-agent`, `org-agent`), with `org` set only on the org agent and the version fields filled;
  - an outdated built-in worker is reported `versionSupported: false`;
  - a non-superadmin user gets `403`;
  - `GET /api/v1/system/agents` now returns `404`.
- The OpenAPI coverage test passes with the new routes declared and removed from the allowlist.
- dash0 Playwright: the Workers page lists a built-in worker with its version and kind; agent row actions are absent on the built-in row. Update the e2e spec that covered the old Agents page.

## To verify
- The undocumented-routes allowlist: `server/internal/app/testdata/openapi_undocumented_routes.txt` does not exist at that path. Find the file or test that lists routes absent from `openapi.yaml`.
- The e2e spec covering Server → Agents: `web/dash0/e2e/agent-system-info.spec.ts` does not exist; grep `server/agents` in `web/dash0/e2e/` to find it.
- How a built-in worker row is told apart from an agent in the `workers` table (a column, or a null agent/org reference), and which "live" filter `ListAllAgents` uses.
