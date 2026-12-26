# SolidPing Documentation

## Roadmap

- [roadmap.md](roadmap.md) — Feature roadmap and priorities (rewritten 2026-07-28: adoption blockers → product completeness → enterprise maturity, plus explicit non-priorities)

## Architecture & Design

- [design/2026-09-24-identity-directions.html](design/2026-09-24-identity-directions.html) — Interactive mock of the four visual directions weighed on 2026-09-24 (Crimson, Sunset, Ink and crimson, Electric blue). Electric blue was chosen, so open it with `?dir=electric`. It is the visual target of the specs `2026-09-24-01..06` (dash0, auth, status0, emails, docs).
- [architecture.md](architecture.md) — System architecture: handler-service pattern, multi-tenancy, distributed checks, data model, scalability
- [api-specification/README.md](api-specification/README.md) — REST API index: conventions, auth legend, and a table of contents for every domain page
  - [api-specification/management.md](api-specification/management.md) — Health, version, limits, memory, bug report, feature flags, scheduling cost, email preview
  - [api-specification/auth.md](api-specification/auth.md) — Login, registration, tokens, 2FA, passkeys, OAuth providers, OIDC, SAML
  - [api-specification/orgs.md](api-specification/orgs.md) — Organizations, settings, org tokens, invitations, members, membership requests
  - [api-specification/entitlements.md](api-specification/entitlements.md) — Per-org limits, the billing-service write API, and the audit log
  - [api-specification/checks.md](api-specification/checks.md) — Checks, validate, export/import/apply, dependencies, clone, labels, check types, groups, severities, badges
  - [api-specification/results-incidents.md](api-specification/results-incidents.md) — Results, incidents and their actions, events, and the live-update WebSocket
  - [api-specification/notifications.md](api-specification/notifications.md) — Notification routes/contacts, delivery history, web push, email suppressions, public unsubscribe
  - [api-specification/on-call.md](api-specification/on-call.md) — Escalation policies, on-call schedules, overrides, iCal feeds
  - [api-specification/status-pages.md](api-specification/status-pages.md) — Status pages, sections, resources, subscribers, status updates, public views and feeds
  - [api-specification/maintenance.md](api-specification/maintenance.md) — Maintenance windows and their check associations
  - [api-specification/integrations.md](api-specification/integrations.md) — Integrations/channels, Slack app endpoints, Freebox pairing and LAN hosts
  - [api-specification/agents.md](api-specification/agents.md) — Deported agent WebSocket, private regions, enrollment tokens, agent inventory
  - [api-specification/discovery.md](api-specification/discovery.md) — Network discovery scans and discovered checks
  - [api-specification/jobs.md](api-specification/jobs.md) — Org jobs, admin job observability, system-wide job observability
  - [api-specification/files.md](api-specification/files.md) — Generic file storage and signed public reads
  - [api-specification/heartbeat.md](api-specification/heartbeat.md) — Heartbeat / cron ping endpoints
  - [api-specification/mcp-oauth.md](api-specification/mcp-oauth.md) — MCP endpoint and the embedded OAuth 2.1 authorization server
  - [api-specification/system.md](api-specification/system.md) — Regions, system parameters, email inbox, activation, scheduling lane load
  - [api-specification/test-and-static.md](api-specification/test-and-static.md) — Test-mode endpoints, SPA/docs/static routes, metrics, CORS preflight
  - [api-specification/tools.md](api-specification/tools.md) — Public check tools: anonymous, guarded, rate-limited `POST /api/v1/tools/run`
  - [api-specification/errors.md](api-specification/errors.md) — Error envelope and standard error codes
- [database-model/README.md](database-model/README.md) — Database schema index: all 50 tables grouped by domain, plus the entity-relationship overview
  - [database-model/core.md](database-model/core.md) — Tenancy root and configuration: organizations, parameters, app_settings, files
  - [database-model/auth.md](database-model/auth.md) — Users, credentials, identity providers, org membership, OAuth client registry
  - [database-model/checks.md](database-model/checks.md) — Checks, groups, labels, dependencies, the lease-based check_jobs scheduler, workers
  - [database-model/agents.md](database-model/agents.md) — Deported org-scoped agents and their one-shot enrollment tokens
  - [database-model/results-incidents.md](database-model/results-incidents.md) — Time-series results, incident lifecycle, notification ledger, severities, audit events
  - [database-model/notifications.md](database-model/notifications.md) — Integrations, per-check channels, escalation policies, on-call schedules, email suppressions
  - [database-model/status-pages.md](database-model/status-pages.md) — Status pages, sections, resources, subscribers, published updates
  - [database-model/maintenance.md](database-model/maintenance.md) — Maintenance windows and the checks/groups they cover
  - [database-model/discovery.md](database-model/discovery.md) — discovered_checks: scan-produced check suggestions awaiting promotion
  - [database-model/entitlements.md](database-model/entitlements.md) — Per-org plan limits and the entitlement change audit trail
  - [database-model/schema-notes.md](database-model/schema-notes.md) — Behavioural notes per table (org slug aliases, parameter keys, roles, workers, results statuses and aggregation, credential encryption) moved out of the backend agent file.
  - [database-model/jobs.md](database-model/jobs.md) — Generic background job queue and the key-value state store
  - [database-model/patterns.md](database-model/patterns.md) — Schema-wide design patterns, migration layout, file locations
- [terraform-provider-api-audit.md](terraform-provider-api-audit.md) — API completeness audit for the out-of-tree Terraform provider: per-resource lifecycle/secret/import coverage and gaps

## Features

End-to-end pages for individual subsystems — read these before touching
the relevant code.

- [features/notifications-and-escalation.md](features/notifications-and-escalation.md) — How a check failure becomes a page: incident lifecycle, channel fan-out, escalation policies, on-call resolution, suppression layers (maintenance windows, cascade rollup, ack/snooze).
- [features/degraded-detection.md](features/degraded-detection.md) — The second, statistical detector beside the confirmation period: the "M of the last N countable probes" rule over failures and over slow successes, the `degraded` incident kind (no cascade, no paging escalation, no auto-publish), the suppression rule that makes it shippable, the off-for-existing/on-for-new per-check rollout, and the availability-denominator regression to watch.
- [features/multistep-checks.md](features/multistep-checks.md) — Multi-step checks (the website crawl): a run is a worker task of kind crawl (cloud workers and agents), its job leased to the run, units reserved and refunded server-side, report diff, run deadline and failures.
- [features/scheduling-review.md](features/scheduling-review.md) — The daily scheduling review: spreading checks out of crowded seconds by pinning their phase (`checks.phase_offset_seconds`), and the per-region add/remove-workers verdict from the capacity workers report.
- [features/check-dependencies.md](features/check-dependencies.md) — Hard vs soft dependency edges, cascade rollup walk, parent-resolve re-evaluation, correlation windows, edge cases.
- [features/entitlements.md](features/entitlements.md) — Per-org limits (`maxChecks`, `maxUsers`, `maxChecksPerMinute`) and where each is enforced; defaults per deployment mode, resolution (defaults → row → live usage), sources, stale fallback, audit log. Note: there are **no** feature toggles.
- [features/saas-mode.md](features/saas-mode.md) — `SP_DEPLOYMENT_MODE=saas`: billing-service signed writes, signing-key rotation, the upgrade-token secret and its operator migration, `make dev-saas`.
- [features/email-inbox-checks.md](features/email-inbox-checks.md) — Passive checks that succeed when an email arrives. JMAP supervisor, per-check token, status resolution priority, mailbox retention, distinction from email-as-channel.
- [features/iphone-push-relay.md](features/iphone-push-relay.md) — How alerts reach the iPhone app: the `webpush` contact whose endpoint is the relay on solidping.io, why neither the relay nor Apple can read an alert, the size limit, and the `SP_APNS_*` push key.
- [features/native-app-bridge.md](features/native-app-bridge.md) — How the iPhone, iPad and Android apps put their settings in the dashboard menu: `window.solidpingApp`, its three messages, the fallback for older servers, and `--safe-bottom`.
- [features/sso.md](features/sso.md) — Single sign-on and OIDC-only instances: the local login switch and its fail-open lock-out guard, the IdP group claim (super admin and org admin, source-tracked grants revoked at the next login, last-admin guards), the `roleChanges` login diagnostics, the OIDC-only first boot with no seeded password admin, and break-glass access.
- [features/mcp.md](features/mcp.md) — Model Context Protocol surface: endpoint, scopes (`mcp` / `mcp:read`), tool inventory, prompts, sessions, protocol version negotiation, how to add a new tool.
- [features/credentials-encryption.md](features/credentials-encryption.md) — Secrets at rest: the KEK/per-org-DEK envelope layers, how the wrapped DEK is stored in `parameters` (`encryption.dek`), the process-lifetime DEK cache and the cold-process failure it can hide, plus the diagnosis table for "credentials could not be decrypted".
- [features/deported-agents.md](features/deported-agents.md) — Deported agents / private locations: customer-hosted check workers, outbound WebSocket protocol, Ed25519 enrollment & reconnect, age-sealed credentials the server cannot decrypt, private-region security boundary, and a competitor comparison.
- [features/agent-auto-upgrade.md](features/agent-auto-upgrade.md) — Agent auto-upgrade: the rolling `upgrade` frame (one agent per region, shared DB slot, timeout, opt-out) and the read-only `<host>/solidping:current` registry proxying ghcr.
- [features/browser-monitoring.md](features/browser-monitoring.md) — Headless-Chrome (chromedp) checks: when to pick browser over http, execution model, capabilities & limits, worker requirements, security model.
- [features/showcase-media.md](features/showcase-media.md) — Regenerable product screenshots and video: the `web/dash0/showcase/` pipeline (`vhs` terminal segment + Playwright dashboard take), `make showcase`, the two-node side-car that puts regions on camera, the cut/time-lapse edit rules, which assets are committed, why the README video is a hand-uploaded GitHub attachment rather than a committed GIF, and the marketing (`solidping-website`) hand-off.
- [features/config-as-code.md](features/config-as-code.md) — Declarative checks: export → edit → `sp apply` loop, the `solidping-managed` scope, reconcile plan (create/update/delete/unmanaged/rename), `${env:}`/`${param:}` secret references, prune + deletion cap, admin gating.
- [features/platform-watchdog.md](features/platform-watchdog.md) — The hourly `platform_watchdog` job, and the per-minute `region_health_sweep` that pages the operator and emails affected orgs when a cloud region goes dark: how the platform reports on ITSELF. Three independent detectors (dark region with assigned work, fleet execution collapse, frozen active incidents), transition-based anti-flood, delivery through the operators' own notification routes, and the out-of-band `solidping_watchdog_*` gauges.
- [features/email-dark-mode.md](features/email-dark-mode.md) — How transactional email renders in a dark inbox: the per-client support matrix, the `light only` pin (why it stays), the designed `prefers-color-scheme` palette in `base.html`, the `?colorScheme=dark` preview, and the still-open, human-gated Gmail un-pin decision plus its device-matrix template.
- [features/live-demo.md](features/live-demo.md) — The public live demo: the positive-allowlist write guard and the `created_by = NULL` immutability trick, why `PUT …/channels` stays excluded, the "never offer what the guard refuses" frontend rule (and the no-op secondary write that masked a successful edit), the `?demo=true` deep link across all four entry points, and the ownership-bounded dependency-edge extension left on the table.
- [features/results-aggregation.md](features/results-aggregation.md) — The raw → hour → day → month results rollup: per-org job, tier boundaries, transactional compaction, pure-Go aggregate math (warning-counts-as-up, degraded promotion, metric suffixes), retention config, consumers (uptimebar, badges, results-API fallback), failure-mode history.
- [features/result-archive.md](features/result-archive.md) — Optional Vortex archive of the rows a compaction deletes: file layout in the file storage, schema, archive-before-delete invariant, merge of late rows, org-deletion reap.

## Conventions

Project-wide standards and naming rules.

- [conventions/database.md](conventions/database.md) — Table naming, soft deletes, audit trails
- [conventions/checker-config.md](conventions/checker-config.md) — Checker configuration for all protocol types (HTTP, TCP, DNS, SMTP, etc.)
- [conventions/checker-metrics.md](conventions/checker-metrics.md) — Metrics compaction suffixes (_min, _max, _avg, _pct, etc.)
- [conventions/regions.md](conventions/regions.md) — Region naming (`$continent-$region-$city`) and wildcard matching; org-relative private regions (`@<slug>`), the audit of every path that matches one, and migration 012
- [conventions/runners.md](conventions/runners.md) — Check & job runner pools: configuration, sizing, fetching architecture, node roles
- [conventions/state-entries.md](conventions/state-entries.md) — State entries table for Slack thread metadata
- [conventions/frontend-urls.md](conventions/frontend-urls.md) — SPA base paths (`/d`, `/s`), the legacy `/dash0` / `/status0` redirects, and dashboard URL routing (`/d/orgs/{orgSlug}/...`)
- [conventions/migrations.md](conventions/migrations.md) — Migration file naming and release-time consolidation rules.
- [conventions/specs-workflow.md](conventions/specs-workflow.md) — The `specs/` directory layout, lifecycle, filename and template.
- [conventions/agent-compatibility.md](conventions/agent-compatibility.md) — How long the server supports old agents (1 month hard minimum, 6 months aim), `MinSupportedAgentVersion`, the changelog-date test, the "Unsupported" badge
- [conventions/agent-commands.md](conventions/agent-commands.md) — Agent-neutral bodies of the `/idea` and `/sync-pg-to-sqlite` slash commands.
- [conventions/dash0-translations.md](conventions/dash0-translations.md) — dash0 i18n rules: locale parity tests, the untranslated-JSX lint rule, per-locale terminology.
- [conventions/crowdin.md](conventions/crowdin.md) — Crowdin sync of the dash0, status0 and email translations: what is synced, upload and download PR, precedence, one-time setup, adding a language
- [conventions/email-templates.md](conventions/email-templates.md) — Transactional email templates: required blocks (preheader, text), the label/value fact grid, and why the subject and plaintext parts render through text/template
- [conventions/email-i18n.md](conventions/email-i18n.md) — Localized emails (en, fr, de, es, zh, ru, pl, ja, ko, it, uk, pt-BR, pt-PT): catalogs and namespace ownership, template funcs (`t`, `tn`, `date`...), resolving a recipient's locale, tone per language, tests
- [conventions/russian-translations.md](conventions/russian-translations.md) — Translating into Russian: the four i18next plural forms, tone and typography, terminology
- [conventions/polish-translations.md](conventions/polish-translations.md) — Translating into Polish: the four i18next plural forms, tone and typography, terminology
- [conventions/japanese-translations.md](conventions/japanese-translations.md) — Translating into Japanese: the `_other`-only i18next plurals, です/ます tone and typography, terminology
- [conventions/korean-translations.md](conventions/korean-translations.md) — Translating into Korean: 합니다체 tone and typography, terminology
- [conventions/italian-translations.md](conventions/italian-translations.md) — Translating into Italian: the two i18next plural forms, tone and typography, terminology
- [conventions/ukrainian-translations.md](conventions/ukrainian-translations.md) — Translating into Ukrainian: the four i18next plural forms, tone and typography, terminology
- [conventions/portuguese-translations.md](conventions/portuguese-translations.md) — Translating into Portuguese: the pt-BR and pt-PT variants, bare `pt` resolves to pt-PT, false friends between them
- [conventions/event-colors.md](conventions/event-colors.md) — Event color scheme: per-type color assignments for check and incident events
- [conventions/frontend-errors.md](conventions/frontend-errors.md) — Frontend error handling by HTTP status code
- [conventions/files.md](conventions/files.md) — File storage seam: backends (local FS, S3), signed URLs, group conventions
- [conventions/generated-client.md](conventions/generated-client.md) — `pkg/client` regeneration cadence (once per batch/release) and ownership; how CI catches a regeneration that doesn't compile
- [conventions/changelog.md](conventions/changelog.md) — Writing CHANGELOG.md entries as user-facing prose for the generated `https://docs.solidping.io/changelog` page; the scope-label lookup table; checking the render before a release ships

## Runbooks

Operational procedures for diagnosing the running system.

- [runbooks/memory-profiling.md](runbooks/memory-profiling.md) — Memory profiling & leak detection: pprof heap/alloc/goroutine/block profiles per role, base-diffing, the off-heap (cgo/SQLite) rule, the `/api/mgmt/memory` snapshot + Prometheus surfaces, baseline/soak procedure, GC levers (`GOMEMLIMIT`/`GOGC`).
- [runbooks/custom-domain-tls.md](runbooks/custom-domain-tls.md) — Custom-domain TLS: single-CNAME verification modes (`shared`/`token`), in-server ACME (`acme.*`) vs. an external TLS proxy, the four edge options (SNI passthrough, dedicated LB, chained instances, external proxy), config reference, acceptance checklist, troubleshooting, and the 2026-08-23 investigation of *intermittent* re-verification failure while `dig` succeeds (class: resolver/transport fault, infra-side).
- [runbooks/invite-link-invalid-or-expired.md](runbooks/invite-link-invalid-or-expired.md) — The 2026-08-31 "invitation link invalid or expired" report was reporter error, not a defect — what to check before re-opening the hunt, and the two lasting fixes that came out of it anyway (error-conflation split, E2E coverage).
- [runbooks/discord-bot-setup.md](runbooks/discord-bot-setup.md) — Provisioning the Discord **bot**: the two credentials login does not need (`SP_DISCORD_BOT_TOKEN`, `SP_DISCORD_PUBLIC_KEY`) and their gopass paths, the install-params/scope and redirect-URI changes the application record needs, and how to verify. Read this when the boot log says "Discord bot disabled: missing configuration".
- [runbooks/ai-provider.md](runbooks/ai-provider.md) — The LLM provider behind AI-authored js checks: the k8xp BytePlus settings and the gopass path of the key, what to check before the first deployment, where the code lives.
- [runbooks/api-testing-with-curl.md](runbooks/api-testing-with-curl.md) — Log in, save a token, and exercise the REST API by hand with curl; default credentials, forced password rotation, troubleshooting.
- [runbooks/claude-cloud.md](runbooks/claude-cloud.md) — Working in a Claude cloud (remote) sandbox with no Docker, secrets or built frontend: `scripts/cloud-setup.sh`, what a clean clone needs (embed placeholders), SQLite smoke server, CI env parity for E2E, what to run before pushing.
- [runbooks/observability-toggles.md](runbooks/observability-toggles.md) — `SP_PROMETHEUS_ENABLED`, `SP_METRICS_SCRAPE_TOKEN`, `SP_PROFILER_ENABLED`, `SP_OTEL_ENABLED`: what each switches and how they interact.
- [runbooks/ci-and-release-triage.md](runbooks/ci-and-release-triage.md) — CI and release states that lie: skipped jobs, conflicting PRs with zero runs, flapping run states, local golangci-lint vs CI parity, the tag-triggered release flow, release-please silent failures and their recovery, and why squash-merged branches look unmerged.
- [runbooks/operations-gotchas.md](runbooks/operations-gotchas.md) — Server behaviours that misled whoever ran a real deployment: unlocked migrations on rollout, env vars that silently do nothing, one callback URL per provider app, signed calls to a renamed org, check diagnosis, silent realtime, connection-pool budgets.

## Testing

- [testing/coverage.md](testing/coverage.md) — Backend coverage: how `make test-cover` and the `backend-postgres` gate measure it, what is excluded (generated/vendored), the baseline, the `COVERAGE_MIN` ratchet, and report-only frontend coverage
- [testing/test-layers.md](testing/test-layers.md) — Which Go test layer runs where (PR CI / nightly / local only): `make test` is `-short` and covers **no** Postgres, `make test-postgres` and the `backend-postgres` job do, `SP_TEST_REQUIRE_POSTGRES` turns a skip into a failure, and the `slowtests` build tag holds the live-network/Docker suites
- [testing/e2e-ci.md](testing/e2e-ci.md) — E2E test infrastructure: CI environment, Playwright config, local execution
- [testing/local-e2e.md](testing/local-e2e.md) — Running dash0 E2E on a laptop: the Postgres side-car recipe, six traps that each fake a red run (stale embed, base URL, env parity...), the `make dev-test` fast path, and how to write specs that survive the full suite.
- [testing/flaky-tests.md](testing/flaky-tests.md) — Flaky tests are bugs: rules, proof techniques (widen the window, wall-clock landmines), and the known shapes in this repo (testcontainer contention, hand-built middleware fixtures).
- [testing/http-test-checks.md](testing/http-test-checks.md) — Fake API test checks: 5 predefined scenarios (stable, flaky, unstable, slow, 503)
- [testing/dash0-e2e-typecheck-and-lint.md](testing/dash0-e2e-typecheck-and-lint.md) — Why `e2e/` has its own tsconfig and scoped lint, and the `page.evaluate` closure guard.

## Integrations

- [slack/README.md](slack/README.md) — Slack app manifests overview; the `/check` and `/comment` slash commands, the `comment_ingestion` (explicit-by-default) setting, inbound thread-reply → incident-comment scopes and the re-authorization requirement
- [slack/manifest-dev.json](slack/manifest-dev.json) — Slack app manifest for development
- [slack/manifest-prod.json](slack/manifest-prod.json) — Slack app manifest for production
- [discord/README.md](discord/README.md) — Discord bot operator setup: application/bot creation, the exact permissions requested and why Manage Threads is needed, the privileged `MESSAGE_CONTENT` intent and its 100-guild review threshold, the two inbound transports (HTTPS interactions + Gateway), Ed25519 verification, guild→org mapping and comment ingestion

## Distribution

- [distribution/packages.md](distribution/packages.md) — every package manager SolidPing is published to (apt, dnf, zypper, apk, pacman, Homebrew, Scoop, winget, Chocolatey, Nix), the repo that builds each one and how it updates
- [distribution/casaos.md](distribution/casaos.md) — CasaOS/ZimaOS app store listing (`deploy/casaos/solidping/`): upstream `IceWhaleTech/CasaOS-AppStore` PR mechanics, the `x-casaos` metadata shape, and the per-release version/changelog bump recipe
- [distribution/yunohost.md](distribution/yunohost.md) — YunoHost native package (`solidping_ynh`, an external repo, not created yet): catalog/`package_check` route, who merges the autoupdate bot's PRs, and why renaming the `solidping-linux-*` release assets silently breaks the package
- [distribution/coolify.md](distribution/coolify.md) — Coolify one-click template (`deploy/coolify/solidping.yaml`, ready for direct "Docker Compose Empty" use): the 1,000-star catalog gate blocking `coollabsio/coolify`, and the three-part upstream PR recipe to run once it's crossed
- [distribution/aur.md](distribution/aur.md) — Arch Linux AUR package `solidping-bin` (`deploy/aur/`, issue #945): `update.sh` renders PKGBUILD/.SRCINFO per release, `test.sh` builds it in an Arch container, the `aur-publish` job pushes it once the `AUR_SSH_PRIVATE_KEY` secret exists
- [distribution/source-tarball.md](distribution/source-tarball.md) — `solidping-<version>-src.tar.gz` release asset for offline distro builds: contents (tree + built web dists + `server/vendor/`), the tag-only `server-release` step that builds it, and the exact build command and `-X` ldflags a packager sets

## Research

- [research/ai-ops-agents.md](research/ai-ops-agents.md) — AI SRE agents (2026-12): how vendors give agents per-service context, runbooks and memory, and gate remediation with autonomy levels, approvals and audit; input for the ops knowledge spec
- [research/alerting-patterns.md](research/alerting-patterns.md) — Monitoring & alerting design ideas distilled from BetterStack and Hyperping research; input for future specs (May 2026)
- [research/screenshot-tools.md](research/screenshot-tools.md) — Go screenshot tools comparison (chromedp, Rod, gowitness, gochro) — recommended Rod at the time; **note the shipped browser checker actually uses chromedp**, so treat this as a historical evaluation
- [research/market-feedback.md](research/market-feedback.md) — What users hate, want, and will pay for: public sentiment about uptime/incident tools from HN, Indie Hackers, dev.to and review aggregators (complements `competitors/`, which covers what the tools *do*)

## Competitors

Market analysis of uptime monitoring services.

- Cross-competitor comparison — [competitors/comparison/](competitors/comparison/)
  - [comparison/README.md](competitors/comparison/README.md) — Index of the comparison set
  - [comparison/overview.md](competitors/comparison/overview.md) — At-a-glance matrix across 8 uptime-first competitors, where SolidPing stands today, and the 2026-07 pricing/market-moves refresh
  - [comparison/pricing.md](competitors/comparison/pricing.md) — Free, entry, mid-tier and 100-monitor pricing brackets with a winner per bracket
  - [comparison/monitor-types.md](competitors/comparison/monitor-types.md) — Check-type matrix across 10 tools (HTTP → game servers, email inbox, custom JS, RUM, third-party dependency monitoring)
  - [comparison/api.md](competitors/comparison/api.md) — Auth, API design, rate limits and endpoint coverage (BetterStack / UptimeRobot / Pingdom)
  - [comparison/features.md](competitors/comparison/features.md) — Monitoring capabilities, notification-channel matrix, advanced features, developer experience
  - [comparison/pros-cons.md](competitors/comparison/pros-cons.md) — Pros, cons and "best for" verdicts per vendor
  - [comparison/use-cases.md](competitors/comparison/use-cases.md) — What to learn from / avoid per vendor, and a recommendation per user type
  - [comparison/solidping-position.md](competitors/comparison/solidping-position.md) — SolidPing advantages, Tier 1/2/3 feature inventory (✅ shipped, ❌ gaps), unique strengths, SaaS pricing proposal
  - [comparison/verdict.md](competitors/comparison/verdict.md) — Summary table and winner-by-category verdict
- [competitors/criteria.md](competitors/criteria.md) — Evaluation framework: pricing, features, protocols, deployment, support
- [competitors/full-list.md](competitors/full-list.md) — Comprehensive directory of all monitoring services
- [competitors/indie-watch.md](competitors/indie-watch.md) — Indie/OSS/emerging entrants surfaced by the marketing-listening pipeline (Peekaping, OneUptime, OpenStatus, failover.io, Status Harbor, exit1, and ~24 more), tracked vs. background
- [competitors/indie-watch-log.md](competitors/indie-watch-log.md) — Dated refresh log of the indie/OSS watch: what was re-checked and what changed (latest 2026-11-29: Uptime Kuma at 34 monitor types, OpenStatus, Gatus, Kuvasz, Maintenant corrections)
- [competitors/positioning.md](competitors/positioning.md) — Competitive positioning & messaging: buyer-profile win/lose, counter-angles, positioning-convergence watch, messaging hooks

### Per-competitor analyses

- BetterStack — [betterstack/](competitors/betterstack/)
  - [betterstack/README.md](competitors/betterstack/README.md) — Index, at-a-glance, headline takeaways
  - [betterstack/monitoring.md](competitors/betterstack/monitoring.md) — Detection logic, recovery, regions/quorum, `validating` state
  - [betterstack/alerting.md](competitors/betterstack/alerting.md) — Severities, escalation policies, on-call, ack/snooze, channels, incident grouping
  - [betterstack/platform.md](competitors/betterstack/platform.md) — Heartbeats, Playwright, status pages, maintenance windows
  - [betterstack/api.md](competitors/betterstack/api.md) — REST surface, auth, pagination, monitor types, fields reference
  - [betterstack/integrations.md](competitors/betterstack/integrations.md) — Outgoing webhooks, Terraform provider, Telemetry/AI features
  - [betterstack/comparison.md](competitors/betterstack/comparison.md) — vs SolidPing capability matrix and lessons
  - [betterstack/sources.md](competitors/betterstack/sources.md) — Source URLs
- Hyperping — [hyperping/](competitors/hyperping/)
  - [hyperping/README.md](competitors/hyperping/README.md) — Index, at-a-glance, headline takeaways
  - [hyperping/monitoring.md](competitors/hyperping/monitoring.md) — Monitor types, HTTP config, intervals, multi-region confirmation
  - [hyperping/alerting.md](competitors/hyperping/alerting.md) — Channels, escalation, on-call, outage-vs-incident model, maintenance
  - [hyperping/platform.md](competitors/hyperping/platform.md) — Heartbeats (Healthchecks), browser checks, status pages
  - [hyperping/api.md](competitors/hyperping/api.md) — API surface, webhooks, community Terraform/SDKs, pricing
  - [hyperping/sources.md](competitors/hyperping/sources.md) — Source URLs
- [competitors/checkly.md](competitors/checkly.md) — Checkly analysis (monitoring-as-code, Playwright)
- [competitors/checkmate.md](competitors/checkmate.md) — Checkmate analysis (Bluewave Labs; self-hosted Node/Mongo, hardware-metrics Capture agent, GlobalPing distribution)
- Gatus — [gatus/](competitors/gatus/)
  - [gatus/README.md](competitors/gatus/README.md) — Index, at-a-glance, key features
  - [gatus/configuration.md](competitors/gatus/configuration.md) — Configuration syntax and technology stack
  - [gatus/deployment.md](competitors/gatus/deployment.md) — Installation, deployment, performance, security
  - [gatus/api.md](competitors/gatus/api.md) — API surface
  - [gatus/alerting.md](competitors/gatus/alerting.md) — Conditions, alert rules, channels
  - [gatus/comparison.md](competitors/gatus/comparison.md) — Strengths, weaknesses, vs SolidPing, use cases
  - [gatus/sources.md](competitors/gatus/sources.md) — Source URLs
- [competitors/healthchecks-io.md](competitors/healthchecks-io.md) — Healthchecks.io analysis (passive/heartbeat monitoring)
- [competitors/kener.md](competitors/kener.md) — Kener analysis (MIT, SvelteKit + Node + required Redis; status-page-first, 12 monitor types, 4 alert channels)
- [competitors/maintenant.md](competitors/maintenant.md) — Maintenant analysis (self-hosted Go, container observability, MCP, Apache-2.0 core + commercial code)
- [competitors/oneuptime.md](competitors/oneuptime.md) — OneUptime analysis (Apache-2.0 + `ee/`; full observability platform on PostgreSQL + ClickHouse + Valkey, per-user cloud pricing, 1-minute self-hosted floor)
- Pingdom — [pingdom/](competitors/pingdom/)
  - [pingdom/README.md](competitors/pingdom/README.md) — Index, at-a-glance, key features
  - [pingdom/monitoring.md](competitors/pingdom/monitoring.md) — Check types in-depth (HTTP, transaction, ping, TCP/UDP, DNS, mail) and global probe network
  - [pingdom/api.md](competitors/pingdom/api.md) — API architecture, auth, core endpoints (3.1), complete API reference
  - [pingdom/pricing.md](competitors/pingdom/pricing.md) — Synthetic and RUM plans, billing, pain points
  - [pingdom/comparison.md](competitors/pingdom/comparison.md) — vs SolidPing, technical considerations, limitations, API design patterns
  - [pingdom/examples.md](competitors/pingdom/examples.md) — Integration examples (HTTP, TCP, DNS, SMTP, results, summary, maintenance)
  - [pingdom/sources.md](competitors/pingdom/sources.md) — Source URLs
- [competitors/phare.md](competitors/phare.md) — Phare analysis (European hosted uptime SaaS, one founder; per-event pricing from €5, public revenue numbers, free custom-domain status pages, first-party Terraform provider, OAuth MCP server; side-by-side with SolidPing Cloud)
- [competitors/pulsetic.md](competitors/pulsetic.md) — Pulsetic analysis (Designmodo; uptime + RUM + **dependency monitoring across 4,300+ third-party status pages**, white-label agency model, first-party MCP server, Team-plan-gated unversioned API)
- [competitors/site24x7.md](competitors/site24x7.md) — Site24x7 analysis (Zoho/ManageEngine all-in-one, 100+ monitor types, AIOps)
- [competitors/statuscake.md](competitors/statuscake.md) — StatusCake analysis (43 probe locations)
- [competitors/upptime.md](competitors/upptime.md) — Upptime analysis (MIT; runs on GitHub Actions, Issues and Pages; HTTP + TCP, 5-minute schedule)
- [competitors/uptime-kuma.md](competitors/uptime-kuma.md) — Uptime Kuma analysis (self-hosted, Vue.js)
- Resource usage benchmark against Uptime Kuma — [benchmark-uptime-kuma/](competitors/benchmark-uptime-kuma/)
  - [benchmark-uptime-kuma/README.md](competitors/benchmark-uptime-kuma/README.md) — Protocol, `make bench-compare`, what may be published
  - [benchmark-uptime-kuma/results-2026-12-24.md](competitors/benchmark-uptime-kuma/results-2026-12-24.md) — First run (0.78.0 and 2.5.13), review of an earlier report, what SolidPing can improve
  - [benchmark-uptime-kuma/results-2026-12-26-macbook-pro.md](competitors/benchmark-uptime-kuma/results-2026-12-26-macbook-pro.md) — Same versions on a MacBook Pro (arm64), default profile, SolidPing loses on CPU
- UptimeRobot — [uptimerobot/](competitors/uptimerobot/)
  - [uptimerobot/README.md](competitors/uptimerobot/README.md) — Index, at-a-glance, headline takeaways
  - [uptimerobot/api.md](competitors/uptimerobot/api.md) — API architecture, auth, rate limits, core v3 endpoints
  - [uptimerobot/api-reference.md](competitors/uptimerobot/api-reference.md) — Complete API reference tables (endpoints, types, status codes, headers)
  - [uptimerobot/heartbeats.md](competitors/uptimerobot/heartbeats.md) — Heartbeat monitoring in-depth (cron, Task Scheduler, Python)
  - [uptimerobot/pricing.md](competitors/uptimerobot/pricing.md) — Free / Solo / Team / Enterprise plans and pricing insights
  - [uptimerobot/comparison.md](competitors/uptimerobot/comparison.md) — vs SolidPing, technical considerations, limitations, API design patterns
  - [uptimerobot/examples.md](competitors/uptimerobot/examples.md) — Integration examples (HTTP, keyword, port, heartbeat, Slack, status page)
  - [uptimerobot/sources.md](competitors/uptimerobot/sources.md) — Source URLs
