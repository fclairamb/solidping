---
pr: own
---

# Data key rotation (`solidping rotate-data-keys`)

## Problem

Phase 2 of `specs/done/2026/12/2026-12-20-01-master-key-rotation.md`, which shipped phase 1
(master key rotation: key ring, `kid`, `solidping rotate-master-key`). When the
master key AND a database dump leaked, re-wrapping the data keys is not enough:
the attacker already holds the unwrapped data keys of that dump. The data keys
themselves must change, so every sealed value is re-encrypted under a fresh one.

## Proposal

- `solidping rotate-data-keys [--org <slug> | --system | --all]` generates a new
  data key for the scope and re-encrypts every sealed value under it.
- Sealed envelopes gain a data-key id (`dkid`), the scope keeps the old data key
  under `encryption.dek.previous` until no sealed value uses it, and reads try
  the key matching `dkid` (absent `dkid`: current, then previous).
- Re-encryption walks every sealed location listed in the "What the envelope
  covers" section of `security.md`, in batches, resumable, idempotent. A test
  enumerates the sealed kinds (`sealing_kinds_test.go`) so a new sealed location
  cannot be forgotten.
- Same fleet gate as phase 1, on the worker version that understands `dkid`
  (workers report it as a capability, like the `kek-<fingerprint>` ones).
- The docs say plainly that this only stops the old dump's data keys from
  opening the *current* database; the secrets in the dump must be changed at
  their source.

## Acceptance Criteria

- [ ] `rotate-data-keys` re-encrypts every sealed location of the scope; a test per sealed kind.
- [ ] `dkid` on new envelopes; envelopes without it still open (current, then previous key).
- [ ] The previous data key is deleted only when no sealed value uses it.
- [ ] Interrupted run: resumable and idempotent (kill between batches).
- [ ] Fleet gate on the `dkid`-aware worker version.
- [ ] `security.md` "Rotating the data keys" section replaces the follow-up note.
- [ ] Tests on SQLite and Postgres.
