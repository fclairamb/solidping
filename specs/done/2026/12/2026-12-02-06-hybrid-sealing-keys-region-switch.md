---
model: opus
effort: high
---

# Sealed credentials use X25519 keys, which are not post-quantum: move to hybrid age keys

GitHub Issue: https://github.com/fclairamb/solidping/issues/1177

Part C of three, the last step. **Depends on** part A
(`2026-12-02-04-minimum-agent-version-notice.md`: `MinAgentVersion`, the outdated notice and
its email family) and part B (`2026-12-02-05-agent-sealing-key-rotation.md`: rotation,
`sealing_public_key` / `previous_sealing_public_key`, multi-identity keys file, re-wrap after
rotation). Do not start it before both are implemented.

## Source

Issue #1177 (maintainer), part C. Someone who copies sealed blobs today (database, backups)
could open them the day X25519 is broken. `filippo.io/age` v1.4.0 deprecates the X25519 API
(staticcheck SA1019, silenced by `//nolint` in #1174). The issue specifies hybrid keys
(ML-KEM-768 + X25519, recipients `age1pq1…` of 1,959 characters, identities
`AGE-SECRET-KEY-PQ-1…`, stanza `mlkem768x25519`, 1,557 bytes per recipient), a per-region
switch for per-agent regions after a 30-day window, the replacement of shared region keys
through the existing flow with a new distribution check, notifications, and docs. Go age
v1.3.2 and `age-encryption` 0.3.1 (dash0) already support hybrid keys.

Constraints restated by the issue: one blob is all classic or all hybrid; a hybrid key cannot
be derived from a classic one; the server holds no identity, so only an agent holding a
listed key can re-wrap a blob; an `SP_AGENT_KEYS` agent cannot save a new key; re-sealing
does not protect copies already taken.

## Problem

Every sealing path assumes X25519:

- `server/internal/crypto/credentials/sealing.go`: envelope `alg` is the constant
  `age-x25519` (`:27`); `GenerateX25519Keypair` (`:108`), `SealForRecipients` (`:122-132`),
  `UnsealWithIdentities` (`:191-200`), `X25519RecipientOf` (`:237`), `ValidateRecipient`
  (`:247`) all parse X25519 only; `ValidateSealedCiphertext(ct, wantStanzas)` (`:260`) rejects
  any non-X25519 stanza (`ErrSealedCiphertextHeader`, `:91`). `MaxSealedCiphertextBytes` is
  64 KiB (`:85`).
- `GenerateX25519Keypair` has two non-test callers: agent key generation
  (`server/internal/agents/crypto.go:223`) and `solidping agent region-key generate`
  (`server/pkg/cli/seal.go:386`).
- Enrollment checks only the `age1` prefix (`server/internal/handlers/agentws/handler.go:354-356`),
  so a malformed key is stored and fails later.
- Per-agent regions seal to every active agent key (`sealing.RecipientsForRegions`,
  `server/internal/sealing/sealing.go:319`); a mixed classic/hybrid list would make age refuse
  the seal.
- `SetRegionKey` (`server/internal/handlers/agents/region_keys.go:132-175`) sets a region key
  without checking that the agents hold it (agents advertise `region-key-<fingerprint>`,
  `sealing.go:391-393`, `server/internal/checkworker/backend/ws.go:600`), so new secrets can be
  sealed to a key no agent can open yet.
- dash0 seals in the browser (`web/dash0/src/lib/sealing.ts`) and validates/generates region
  keys (`web/dash0/src/components/shared/region-key-cell.tsx`); the cross-implementation
  fixture `web/dash0/src/lib/__fixtures__/browser-sealed.json` is classic only.

## Why a spec

- A DB migration (`next_sealing_public_key`) and per-region window state.
- Changed API behaviour (`PUT …/region-key` 409, enrollment refusal), new hello fields, new
  events, a recurring job.
- Correctness hinges on cryptography, on who can re-wrap which blob, and on concurrency of the
  region switch; mistakes lose access to customer secrets.

## Proposal

### Formats (`server/internal/crypto/credentials`)

1. `KeyKind(recipient) (Kind, error)`: `age1pq1` prefix is hybrid, any other `age1` is
   classic; the key is then parsed with the parser of its kind (`age.ParseHybridRecipient` /
   `age.ParseX25519Recipient`). Same for identities (`AGE-SECRET-KEY-PQ-1` vs
   `AGE-SECRET-KEY-1`). A prefix match alone never validates.
2. `GenerateSealingKeypair()` generates hybrid only. `GenerateX25519Keypair` moves to a test
   helper; no call to `age.GenerateX25519Identity` remains in non-test code.
3. Envelope: `v: 2` unchanged; `alg` is `age-x25519` or `age-mlkem768x25519` and must match
   the recipients' kind (checked on read and write).
4. `SealForRecipients` refuses a mixed list with `ErrMixedRecipientKinds` before calling age.
5. `ValidateSealedCiphertext(ct, kind, wantStanzas)`: every stanza is of `kind`, count equals
   the fingerprints. Callers pass the kind derived from the envelope `alg`.
6. `MaxSealedCiphertextBytes` stays 64 KiB. Exceeding it in a per-agent region returns an
   error that says to use a shared region key.
7. Classic keys still parse and open blobs; the two `//nolint:staticcheck` on
   `ParseX25519Recipient` stay with the reason "classic keys still open existing blobs".
   `UnsealWithIdentities` and `X25519RecipientOf` (renamed `RecipientOf`) accept both kinds.

### No new classic key

8. Enrollment parses the key (step 1) and refuses a classic key with error code
   `SEALING_KEY_CLASSIC` whose message names the minimum agent version to install. The enroll
   frame keeps the field `x25519PublicKey`. Reconnects of agents already enrolled with a
   classic key are not refused.
9. `SetRegionKey` refuses a classic recipient (`ErrInvalidRegionKey` with a reason).
   `solidping agent region-key generate` and dash0 generate hybrid keys; dash0 validates
   `age1pq1` followed by 1,952 bech32 characters (`region-key-cell.tsx`).
10. A rotation (part B) accepts only a hybrid key (`ROTATION_WEAKER_KEY` /
    `ROTATION_INVALID_KEY` otherwise).
11. Raise `MinAgentVersion` (part A) to the release that ships this spec.
12. Both hellos carry `sealingKinds: ["x25519", "mlkem768x25519"]`. A new agent generates a
    hybrid key when the list has `mlkem768x25519`, a classic key otherwise (older server).

### Conversion of an agent

13. At connect, an agent holding only a classic key, reporting `rotate-key`, and seeing
    `mlkem768x25519` in `sealingKinds` rotates to a new hybrid key (part B protocol, event
    trigger `conversion`). This is the only automatic rotation.
14. An agent with a read-only identity and a classic key logs an ERROR at each start naming
    `solidping agent keys rotate`. The agent lists expose `sealingKeyUpdateNeeded`; dash0
    shows "Key update needed" with the command (test id `<cell>-key-update-needed`).
15. Single-recipient uses (claim-time re-seal in `handlers/agentws`, challenges) use the
    agent's hybrid key as soon as it is registered (current or next).

### Per-agent regions: the switch

16. Migration: `agents.next_sealing_public_key TEXT NULL`. A per-agent region is **classic**
    when any active agent's `sealing_public_key` is classic, **hybrid** otherwise. Blobs are
    sealed only to keys of the region's kind (`RecipientsForRegions`).
17. In a classic region, a rotation (or enrollment) to a hybrid key stores it in
    `next_sealing_public_key` instead of `current`; the identity hello reports it as `next`;
    the agent does not resend `rotate-key` for it and keeps its classic identity.
18. **Window**: the first hybrid key in a classic region opens it; the start time is stored
    per org and region in the org parameter `sealing.region_windows` (JSON map region ->
    `{startedAt, emailsSent}`).
19. **Switch condition**, evaluated on every rotation, enrollment, agent removal or status
    change in the region, and by an hourly job:
    - every active agent has a hybrid key (current or next): switch now;
    - else, 30 days after the window start, switch when at least one **converted** agent
      exists (holds a classic key of the region and a hybrid key);
    - else, no switch; the window stays open.
20. **Switch**, one transaction under a per-region lock (`server/internal/db/dblock`): for
    every agent with `next`: `previous := current`, `current := next`, `next := null`; delete
    the window; write the `private_region.sealing_switched` event (target the region). Then
    start part B's re-wrap for every sealed blob of the region, targeted at converted agents.
21. **Out of sync**: an active agent with no hybrid key at the switch. It keeps running blobs
    that still list its key and receives no new ones; event `agent.out_of_sync`; dash0 badge
    (test id `<cell>-out-of-sync`). When it later registers a hybrid key, it becomes current
    at once and a re-wrap adds it.
22. **New agent in a classic region** enrolls with its hybrid key (stored as `next`), opens
    the window, receives sealed checks after the switch; dash0 shows it as waiting with the
    switch date.
23. A blob no agent can re-wrap (no holder of its classic keys has a hybrid key) stays as it
    is and is listed on the Re-seal page
    (`web/dash0/src/routes/orgs/$org/organization.private-locations.reseal.tsx`).

### Shared regions

24. No window. The user replaces the classic region key with the existing flow
    (`SetRegionKey`); the retired key's blobs are re-wrapped by an agent holding the old
    identity, as today.
25. **Distribution check**, for every key set, classic region or not: when an active agent of
    the region does not report `region-key-<fingerprint>` for the new key, `PUT
    /private-regions/:slug/region-key` answers `409` with code `REGION_KEY_NOT_DISTRIBUTED`
    and the list of those agents. `force: true` in the body (`SetRegionKeyRequest`,
    `region_keys.go:23`) sets it anyway. dash0 shows the list and confirms before sending
    `force` (test ids `region-key-not-distributed-list`, `region-key-force-confirm`).
26. The server never drops a classic region key by itself; dash0 shows "Region key in the old
    format" on the region (test id `region-key-classic-warning`).

### Notifications

27. Same recipients and template family as part A. Per window and per org, at most three
    emails, tracked in `emailsSent`: (1) 24 h after the window opened and still open: agents
    to update and the switch date; (2) 7 days before the switch date; (3) at the switch, when
    an agent is out of sync.
28. Once per org (org parameter `sealing.classic_notice_sent`): 24 h after the server first
    sees a classic shared region key or an agent with a read-only identity and a classic key.

### Docs and changelog

29. The agent docs explain the conversion, the 30 days, `solidping agent keys rotate`, the
    replacement of a region key, and that after the conversion credentials must be changed
    when a copy of the old blobs may exist.
30. `wiki/conventions/agent-compatibility.md` records the enrollment refusal of classic keys
    as an explicit exception to "the server never refuses an agent because of its version".
31. A `CHANGELOG.md` entry names the minimum agent version.

## Tests

- Cross-implementation fixture: a blob sealed by `age-encryption` with a hybrid key
  (`web/dash0/src/lib/__fixtures__/browser-sealed-hybrid.json`) opened by the Go tests
  (`sealing_browser_test.go`), and a Go-sealed hybrid blob opened by a Vitest test.
- Mixed-list refusal in Go (`SealForRecipients`) and in dash0 (`sealing.ts`).
- `ValidateSealedCiphertext` with a wrong kind, a mixed stanza set, a wrong count; `alg`
  mismatch refused.
- Switch: every agent converted (immediate switch); switch at 30 days with one agent out of
  sync; no switch at 30 days with no converted agent; new agent in a classic region; late
  agent joining after the switch; agent removal triggering the switch; two concurrent
  triggers switch once.
- Enrollment of an old binary with a classic key gets `SEALING_KEY_CLASSIC` with the version.
- Region key check: `409 REGION_KEY_NOT_DISTRIBUTED` listing missing agents; success with
  `force: true`; success when every active agent reports the key; classic recipient refused.
- Notifications: each of the three window emails sent once; the once-per-org classic notice.
- A test (or lint rule) that no non-test file calls `age.GenerateX25519Identity`.

## To verify

- The hybrid API names in the vendored age version (`age.GenerateHybridIdentity`,
  `age.ParseHybridRecipient`, `age.ParseHybridIdentity`, or the `mlkem768x25519` package).
- That the dash0 `age-encryption` 0.3.1 API exposes hybrid identity generation and recipients.
- Every place that compares `alg` to `age-x25519` (grep `sealedEnvelopeAlg`).

## Resolved open questions

1. **Where is the window state stored?** In an org parameter `sealing.region_windows`, like
   the region keys (`sealing.go:29-33`), so no new table. (autopilot: recommended answer)
2. **When is the switch evaluated?** On each event that changes the region's agents or keys,
   plus an hourly job for the 30-day deadline. (autopilot: recommended answer)
3. **Is 30 days configurable?** No: a constant, overridable in tests only.
   (autopilot: recommended answer)
4. **Which version does `MinAgentVersion` take?** The release that ships this spec: the next
   minor after `.release-please-manifest.json`'s current version, set in the implementing PR
   and named in the changelog entry. (autopilot: recommended answer)
5. **Does refusing classic enrollment break the compatibility rule?** It refuses only new
   enrollments of agents that cannot generate hybrid keys; existing agents keep reconnecting.
   Record it as an explicit exception in `wiki/conventions/agent-compatibility.md`.
   (autopilot: recommended answer)
6. **New event type for the switch?** Yes, `private_region.sealing_switched` (target the
   region, payload switched and out-of-sync agents), alongside `agent.out_of_sync` per agent.
   (autopilot: recommended answer)

## Closing the issue

This spec closes #1177 (parts A and B are delivered by
`2026-12-02-04-minimum-agent-version-notice.md` and
`2026-12-02-05-agent-sealing-key-rotation.md`). The implementing PR body **must** carry
`Closes #1177`. When the spec is archived to `specs/done/`, verify the issue is closed and,
if not, close it by hand:

    gh issue close 1177 --comment "Implemented by <PR or commit>; spec: <archived spec path>"
