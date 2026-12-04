---
model: sonnet
effort: medium
pr: install-pings
automerge: false
---

# Server > Usage page: explain the usage ping and show the exact payload

## Problem

The daily usage ping (spec `2026-12-04-02`) is on by default. An operator must be able to see, in the product, why it exists, how it works and the exact JSON their install sends. Today that is only reachable with `curl` on `GET /api/v1/system/usage`.

## Proposal

1. **Hook** in `web/dash0/src/api/hooks.ts` (next to `useSystemParameters`, `:5465`): `useSystemUsage()` on `GET /api/v1/system/usage`, with the response type from spec `2026-12-04-02` (`enabled`, `disabledReason`, `endpoint`, `optOutEnvVar`, `nextPingAt`, `lastSentAt`, `lastStatus`, `payload`).

2. **Route** `web/dash0/src/routes/orgs/$org/server.usage.tsx`, and a "Usage" tab in `server.tsx` (tabs array at `:16`, after Analytics). The layout already redirects non super admins. Read-only page, no form. Three cards:
   - **Why**: SolidPing is self-hosted, so the project cannot see how many installs exist or which features are used. This ping is the only signal, and it decides what gets built and what gets kept.
   - **How**: once a day, to `endpoint`. A random install ID. Counts, versions and host facts only: no name, URL, email, slug or check configuration. The receiver does not store the IP address (it keeps a hash whose key changes daily, to limit spam), and its source is public. Links: the docs page `/docs/configuration/usage-ping` and `https://github.com/fclairamb/install-pings`. How to turn it off: set `optOutEnvVar` to `true` and restart, shown with `CopyableCode`.
   - **What is sent**: a status badge (enabled, or disabled with its reason: opt-out variable, test or demo run mode, development build), `nextPingAt` and `lastSentAt` as relative times with the absolute time in a tooltip, `lastStatus`, and the payload pretty-printed with a copy button. When disabled, the heading says this is what would be sent.

3. **Reuse the shipped primitives**: `components/ui/copyable-code.tsx` for the payload and the env line, `Card`, `Badge`, `Alert` as on `server.analytics.tsx`. Read the design reference first (`src/routes/orgs/$org/design-reference.tsx`). If the payload needs a variant that is not there, add it to the reference page in the same change.

4. **Translations**: every string in `src/locales/{en,fr,de,es,zh}/server.json`, under `tabs.usage` and a `usage` block. The payload itself is not translated.

5. **`data-testid`s**: `usage-status-badge`, `usage-disabled-reason`, `usage-endpoint`, `usage-next-ping`, `usage-last-sent`, `usage-payload`, `usage-payload-copy`, `usage-optout-code`, `usage-docs-link`, `usage-source-link`.

6. **Mobile**: the payload block scrolls horizontally inside its card, the page never does.

## Tests

- `web/dash0/e2e/server-usage.spec.ts` (side-car server in test mode, see `wiki/testing/local-e2e.md`), signed in as the super admin `test@test.com`:
  - the Usage tab opens the page, the URL ends with `/server/usage`;
  - `usage-status-badge` shows the disabled state and `usage-disabled-reason` names the run mode (test mode never sends);
  - `usage-payload` parses as JSON, has `schemaVersion`, `version` and `metrics.checks`, and has no `installUid`;
  - `usage-optout-code` contains `SP_I_USE_BUT_DONT_WANT_TO_HELP`;
  - a 375px-wide viewport has no horizontal page scroll.
- The same spec, enabled state: route-mock `GET /api/v1/system/usage` with `enabled: true`, an `installUid`, `nextPingAt` and `lastStatus: "ok"`, and assert the badge, the next ping and the UID render. This is the positive control for the disabled assertions.
- A non super admin is redirected away from `/server/usage` (same assertion as the other server pages in `e2e/server-admin.spec.ts`).
- `bun run test:unit` stays green (locale parity across the five languages), `bun run lint:e2e` and `bun run typecheck:e2e` too.
