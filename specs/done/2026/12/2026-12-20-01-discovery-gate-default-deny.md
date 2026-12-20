---
model: opus
effort: high
---

# A `user` member turns discovery on through the template, version-restore and propagate paths

## Problem

Found by the security scan of 2026-12-20 (finding N1).

Severity: Medium. Who can trigger it: any member with the `user` role (or a viewer with a team edit right on `orgTeamChecks` routes), on a deployment whose egress policy allows private targets (the self-hosted default) or on an org with a private-location agent started with `SP_AGENT_DISCOVERY_ENABLED`. Not released yet: the gate came with #1642 (bd8f8749f) and the `lan-scan` listing with #1665 (3433fe766). No tag contains either (latest is v0.72.0), so this must be fixed before the next release.

- Only an admin may add, change or remove the `discovery` key of a check (`ErrDiscoveryAdminOnly`, `server/internal/handlers/checks/discovery.go:20-23`). A check with discovery on lists what its target holds, on a schedule: for a `lan-scan` check, every host and open port of the configured ranges (`server/internal/checkers/checklanscan/checker.go:166-200`).
- The gate is default-allow: `CanEditDiscovery` returns true for a context that carries no mark (`discovery.go:41-46`). The comment says an unmarked context is "a system path (promotion, template sync, boot repair)" (`discovery.go:32-35`).
- Only these REST paths mark the context, through `h.discoveryCtx` (`server/internal/handlers/checks/handler.go:525-529`): create (`:584`), update (`:664`), upsert (`:752`), bulk update (`:857`), import (`:976`), apply (`:1030`), plus MCP (`server/internal/mcp/handler.go:557`).
- These caller-driven paths pass `req.Context()` unmarked, so the gate lets them through:
  - `POST /orgs/:org/checks/from-template` (`server/internal/app/server.go:1299`, `orgTeamChecks`): `CreateCheckFromTemplate` (`templates_handler.go:57`). The service merges the caller's own `req.Config` over the template document's config (`template_share.go:956`) and calls `CreateCheck` (`:969`). The caller picks the type (`lan-scan`), the ranges and `discovery.enabled`. The template hash only covers the document, which the caller also sends.
  - `POST /orgs/:org/checks/:checkUid/versions/:version/restore` (`server.go:1418`, `orgChecks`): `RestoreCheckVersion` (`versions_handler.go:105`) → `applySnapshot` → `UpdateCheck` (`versions.go:319,430`). `snapshotPatch` (`versions.go:433`) copies the whole target config, `discovery` included, so a member can turn back on a discovery an admin turned off.
  - `POST /orgs/:org/checks/:checkUid/template/propagate` (`server.go:1394`, `orgTeamChecks`): `PropagateTemplate` (`templates_handler.go:95`) → `UpdateCheck` (`template_sync.go:481`). It pushes the template's `discovery` key onto every linked check.
- Impact: the member gets a recurring LAN host and port scan, from the server's network or from the org's discovery-enabled agent, with the results stored as findings readable by every member. That is the capability the admin-only rule exists to keep from them. A `user` can already create single `tcp` checks to private addresses, so the gain is the automated sweep, not reachability itself.
- Not affected: the importers (`orgChecksAdmin`, `server.go:1354-1355`, admin-only), `discovery.RestoreCheck` (admin-only).

## Proposal

1. Make the gate fail closed: `CanEditDiscovery` returns false for an unmarked context (`discovery.go:41-46`). Add an explicit system mark (for example `WithDiscoverySystem(ctx)`) and set it on the real system paths only: promotion, boot repair, listing follow-ups, and the template-sync job if it runs without a caller. Grep every `CreateCheck`/`UpdateCheck`/`UpsertCheck` caller outside `handlers/checks/handler.go` to find them, and give each one either the caller's mark or the system mark.
2. Mark the three handlers above with `h.discoveryCtx(req.Context(), req)`: `CreateCheckFromTemplate` (`templates_handler.go:57`), `PropagateTemplate` (`templates_handler.go:95`), `RestoreCheckVersion` (`versions_handler.go:105`). Do the same for `ApproveCheckVersion` (`versions_handler.go:121`, `versions.go:360`): the approver's role decides.
3. `validateDiscoveryGate` compares with the stored check through `tunnelSelfFrom(ctx)` (`discovery.go:62-67`). Check that restore and propagate set it, so a restore that leaves `discovery` unchanged still passes for a `user`.
4. Update the comment at `discovery.go:32-35` to describe the new rule.

## Tests

- `server/internal/handlers/checks`: a `user`-role caller on `POST /checks/from-template` with a `lan-scan` config and `discovery.enabled: true` gets 403 `ErrDiscoveryAdminOnly`; it fails before the fix. Positive control: the same request by an admin creates the check, and a `user` creating from the same template without a `discovery` key succeeds.
- Restore: an admin enables discovery (version 2), disables it (version 3); a `user` restoring version 2 gets 403. Positive control: a `user` restoring a version whose `discovery` equals the current one succeeds.
- Propagate: a template with discovery, linked to a check without it; a `user` propagating gets 403, an admin succeeds.
- Unit test of `CanEditDiscovery`: unmarked context is false, system mark is true, admin mark is true, non-admin mark is false.
- Existing promotion and boot-repair tests still pass (they now need the system mark).

## To verify

- `CloneCheck` (`handler.go:790`, `service.go:5882` copies `source.Config`) bypasses `CreateCheck`. Check whether a clone of a discovery check starts a listing (`syncDiscoveryStates`, `service.go:3620,3761`). If it does, a `user` cloning an admin's discovery check gets a second listing; strip `discovery` from a clone made below admin, or gate it.
- Whether any other route writes check config through `UpdateCheck` with an unmarked context (check groups bulk actions, MCP tools other than the one marked at `mcp/handler.go:557`). Step 1 makes them fail closed either way; a test per route keeps them that way.
