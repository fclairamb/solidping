---
model: opus
effort: high
---

# An agent cannot replace its sealing key

GitHub Issue: https://github.com/fclairamb/solidping/issues/1177

Part B of three (A: `2026-12-02-04-minimum-agent-version-notice.md`, B: this spec,
C: `2026-12-02-06-hybrid-sealing-keys-region-switch.md`). Independent of part A; part C uses
the rotation built here to convert agents to hybrid keys.

## Source

Issue #1177 (maintainer), part B. Credentials of private-region checks are sealed with age
X25519 keys, which are not post-quantum. Before switching to hybrid keys (part C), an agent
must be able to replace its sealing key: on demand (admin action or operator command), proven
by possession of both keys, followed by a peer re-wrap of every blob that lists the old key.
Rotating a shared region key already exists and is out of scope here.

## Problem

- An agent's sealing key is fixed at enrollment: it is generated once
  (`server/internal/agents/crypto.go:217-223`, `GenerateAgentKeys` calling
  `credentials.GenerateX25519Keypair`), stored as `x25519Recipient`/`x25519Identity` in the
  keys JSON (`crypto.go:206-212`), persisted by `persistIdentity`
  (`server/internal/agentmode/agentmode.go:402`) and sent once on enroll
  (`ClientFrame.X25519PublicKey`, `server/internal/agents/protocol.go:93`). The server stores it
  in `agents.x25519_public_key` (`server/internal/db/models/agent.go:55-57`). Nothing updates it
  afterwards.
- The agent loads a single sealing identity (`loadIdentity`, `agentmode.go:363`) plus region
  identities (`loadRegionIdentities`, `agentmode.go:491`); the re-wrap executor opens
  challenges with `e.identities()` (`server/internal/rewraptask/executor.go:52`, `:138`), so
  several identities are already supported on the opening side.
- Re-wrap tasks are only started by `POST /orgs/:org/sealing/rewrap`
  (`server/internal/handlers/checks/rewrap.go:47`, calling `rewraptask.Server.Start`,
  `server/internal/rewraptask/server.go:274`). A result is stored `unconfirmed` when no second
  agent can confirm it (`server.go:160-166`), which in a single-agent region would flag every
  check after each rotation.
- Possession challenges exist: `credentials.NewSealedChallenge` /
  `OpenSealedChallenge` (`server/internal/crypto/credentials/challenge.go:31`, `:49`).
- An agent configured through `SP_AGENT_KEYS` (`server/internal/config/config.go:216-233`) has
  no writable keys file.
- Duplicate-key refusal exists only at enrollment (`refuseDuplicateKey` / `isDuplicateKey`,
  `server/internal/handlers/agentws/handler.go:415-460`), against live agents and region keys.

## Why a spec

- A DB migration (column rename, new columns, key history).
- A new API endpoint, new socket frames, a new CLI command, a new event type.
- Correctness hinges on authentication (proof of possession), concurrency (one rotation at a
  time, crash recovery) and the integrity of sealed data.

## Proposal

### Agent identity file

1. `AgentKeys` (`crypto.go:204-215`) gains `SealingIdentities []string json:"sealingIdentities,omitempty"`,
   newest first. Recipients are derived (`credentials.X25519RecipientOf`, generalised to any
   age identity in C). Reading a file without it: `SealingIdentities = [X25519Identity]`.
   While the newest identity is classic, keep `x25519Identity`/`x25519Recipient` filled with
   **the identity the server currently seals to** so an older binary still starts.
2. The agent opens blobs and challenges with every sealing identity plus the region
   identities.
3. Saving is atomic: temporary file in the same directory, fsync, rename, fsync the directory
   (extend `persistIdentity`, `agentmode.go:402`).

### Server storage (one migration, Postgres and SQLite)

4. Rename `agents.x25519_public_key` to `sealing_public_key`; rename the model field to
   `SealingPublicKey` and update every reader (`checkworker/backend/ws.go`,
   `rewraptask/server.go`, `sealing/sealing.go`, `handlers/agentws/handler.go`,
   `handlers/agents/service.go`). The enroll frame keeps its JSON name `x25519PublicKey`.
5. Add `agents.previous_sealing_public_key TEXT NULL`.
6. Add table `agent_sealing_key_history (agent_uid, fingerprint, created_at)`, primary key
   `(agent_uid, fingerprint)`, filled at enrollment and at each rotation (backfill the current
   key of every agent in the migration). It backs the "never reuse a key" rule.

### Protocol (authenticated agent socket)

7. New client frames `rotate-key` (`newSealingPublicKey`) and `rotate-key-proof`
   (`currentAnswer`, `newAnswer`); new server frames `rotate-key-challenge`
   (`currentChallenge`, `newChallenge`) and `rotate-key-request` (server asks the agent to
   rotate). Constants next to the others in `protocol.go:35-80`.
8. Server-side checks on `rotate-key`, in this order, each answering `error` with its own code
   and changing nothing:
   - the key parses as an age recipient of a supported kind (`ROTATION_INVALID_KEY`);
   - equal to the current key: answer `ack` (retry after a crash);
   - `previous_sealing_public_key` is set and some blob still lists it
     (`ROTATION_IN_PROGRESS`);
   - weaker than the current key: hybrid replaced by classic (`ROTATION_WEAKER_KEY`);
   - equal to another live agent's key, a current or retired region key of the org
     (`sealing.KnownRegionRecipients`, `sealing.go:279`), or a fingerprint in this agent's
     history (`ROTATION_DUPLICATE_KEY`).
   Then send `rotate-key-challenge`: one challenge sealed to the current key, one to the new
   key, kept in the connection state, expiring after 60 s.
9. On `rotate-key-proof`: both answers checked with `credentials.ChallengeAnswered`
   (constant time). In one transaction: `previous := current`, `current := new`, history row,
   event `agent.sealing_key_rotated` (agent, old and new fingerprints, trigger). Answer `ack`.
   Wrong proof, expiry, or a concurrent rotation (`UPDATE … WHERE sealing_public_key = <old>`
   affecting 0 rows) answers `error` and changes nothing.
10. The identity hello (`handler.go:289`, `:1025`) carries `sealingFingerprints`
    (`{current, previous}`) for this agent.

### Re-wrap after a rotation

11. After the commit, call `rewraptask.Server.Start` for every check whose sealed envelope
    lists the old fingerprint (`credentials.SealedRecipientFingerprints`,
    `server/internal/crypto/credentials/sealing.go:487`), targeted at the rotating agent.
12. New rule in `rewraptask.Server.complete` (`server.go:166`): when every recipient
    fingerprint of the new blob belongs to the re-wrapping agent (its current or previous
    key), store it without `unconfirmed`. Otherwise keep the second-agent confirmation.
13. Clear `previous_sealing_public_key` when no blob lists its fingerprint: checked after each
    re-wrap completion of that agent and by an hourly sweep.

### Agent behaviour

14. Rotation: generate the new identity, save the keys file with both identities, only then
    send `rotate-key`, answer the challenge, wait for `ack`.
15. At every connect: if the newest identity is not the server's `current`, send `rotate-key`
    (completes a crashed rotation). Drop an older identity only when the hello reports no
    `previous` for it (never on a timer), and save the file.
16. An agent whose keys file is writable reports the capability `rotate-key`; an agent started
    with `SP_AGENT_KEYS` does not. On `rotate-key-request`, an agent with the capability runs
    step 14.
17. CLI `solidping agent keys rotate` (next to `solidping agent region-key`,
    `server/pkg/cli/seal.go:357-386`): reads the identity (`SP_AGENT_KEYS` or `--file`), adds a
    new sealing identity on top, and prints the new base64 value for the secret (or rewrites
    `--file` atomically). At its next start the agent follows step 15.

### API and dash0

18. `POST /api/v1/orgs/$org/agents/$uid/rotate-sealing-key` (org admin): sends
    `rotate-key-request` to the connected agent and answers `202`. `409` with a reason code
    when the agent is offline (`AGENT_OFFLINE`), lacks `rotate-key` (`AGENT_CANNOT_ROTATE`,
    the message names `solidping agent keys rotate`), or a rotation is in progress
    (`ROTATION_IN_PROGRESS`). OpenAPI updated.
19. dash0: a "Rotate key" action on the agent row (private locations list and agent detail
    page), with a confirmation dialog; test ids `agent-rotate-key-button`,
    `agent-rotate-key-confirm`. Disabled with the reason when the agent does not report
    `rotate-key`.

### Docs

20. The agent docs describe the rotation, `solidping agent keys rotate`, and state that a
    re-sealed blob does not protect copies of the old blob: after a leak, change the
    credentials.

## Tests

- End to end (agentws + rewraptask, two-agent and single-agent regions): rotation registers
  the new key, blobs are re-wrapped, single-agent re-wrap stored without `unconfirmed`,
  `previous` cleared, the agent drops its old identity.
- Crash: the keys file holds the new identity before `rotate-key` is sent; a restart between
  save and `ack` completes the rotation on reconnect; `rotate-key` for the current key
  answers `ack`.
- Refusals: wrong proof for the old key, wrong proof for the new key, expired challenge,
  duplicate key (other agent, region key, retired region key, own past key), weaker key,
  rotation already in progress. Each leaves the row unchanged.
- API: `409 AGENT_CANNOT_ROTATE` for an agent without `rotate-key`, `409 AGENT_OFFLINE`,
  `403` for a non-admin.
- Keys file: a file without `sealingIdentities` loads as before; the classic fields stay
  filled for older binaries.
- CLI: `agent keys rotate` output loads and holds both identities.
- dash0: Vitest of the action's disabled state; Playwright of the confirmation.

## To verify

- Which other sealed blobs list agent fingerprints besides check credentials (for example
  `server/internal/crypto/credentials/conn_secrets.go`, `param_store.go`,
  `server/internal/db/sysparamseal`): include them in step 11 if they do.
- How the server sends an unsolicited frame to a connected agent (the `upgrade` and
  `trace-request` frames are the models).

## Resolved open questions

1. **"A key this agent already used": how is it known?** A history table of fingerprints per
   agent (step 6), backfilled with current keys. Fingerprints only, no recipients.
   (autopilot: recommended answer)
2. **When is `previous_sealing_public_key` cleared?** After each re-wrap completion of the
   agent, plus an hourly sweep for blobs removed or re-sealed by other paths.
   (autopilot: recommended answer)
3. **Event `trigger` values.** `admin` (API), `agent` (agent-initiated at connect, including
   after `agent keys rotate`), and `conversion` (reserved for part C).
   (autopilot: recommended answer)
4. **Which key kind does a rotation generate before part C?** The same kind as today
   (classic); part C switches generation to hybrid. The "never weaker" rule is implemented now
   so C only adds the kind. (autopilot: recommended answer)
5. **Where is the dash0 action?** On the org private locations list and the agent detail page,
   not on the server agents page (operators of a system agent use the CLI).
   (autopilot: recommended answer)

## Closing the issue

This spec does not close #1177 by itself: part C
(`2026-12-02-06-hybrid-sealing-keys-region-switch.md`) does. The implementing PR body
references it as `Part of #1177`.
