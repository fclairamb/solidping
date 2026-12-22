# Master key rotation

## Problem

There is no way to change the encryption master key (`SP_ENCRYPTION_MASTER_KEY` /
`SP_ENCRYPTION_MASTER_KEY_FILE`). The server takes exactly one key, and a server
started with a different key refuses to start because it cannot open the wrapped
data keys. The original encryption spec
(`specs/done/2026/05/2026-05-02-18-credentials-encryption.md`) punted rotation to
"future work", and `web/docs/docs/configuration/security.md` only says "Rotating
it requires re-encrypting existing data", with no procedure.

An operator whose master key leaked (a key file copied off a host, a key pasted
in a log or a ticket, a departing admin who had it) has nothing to do today but
keep the leaked key.

What the master key protects today: it is the KEK and wraps only data keys.

- one data key per organization, in the org parameter `encryption.dek`;
- the system data key, in the system parameter `encryption.system_dek`.

Every sealed value (check secrets, connection credentials, secret system and org
parameters, SAML and VAPID private keys, TLS assets, TOTP seeds, pending device
tokens) is encrypted with one of those data keys, never with the master key
directly (`server/internal/crypto/credentials/service.go`, `system_sealer.go`).
So changing the master key means re-wrapping a handful of rows, not re-encrypting
every secret.

## Threat model: what rotation fixes and what it does not

| What leaked | Effect | Remedy |
|---|---|---|
| The master key only | An attacker who later gets a database dump could open it | **Master key rotation** (phase 1): after it, the leaked key opens nothing in the current database |
| The master key and a database dump | The attacker can unwrap the data keys of that dump, so every secret in it | Phase 1 **plus** data key rotation (phase 2), **and** changing the real credentials at their source (check passwords, tokens, `SP_AUTH_JWT_SECRET`, SSO secrets…): no re-encryption makes a stolen plaintext secret unknown again |

Database backups taken before a rotation still need the old key. Rotation does
not reach into backups; the procedure tells the operator to keep the old key with
those backups, or to destroy them.

## Proposal

### Key ring and fingerprints

- The server loads a **current** key and zero or more **previous** keys.
  - Current: `SP_ENCRYPTION_MASTER_KEY` or `SP_ENCRYPTION_MASTER_KEY_FILE`, unchanged.
  - Previous: new `SP_ENCRYPTION_MASTER_KEY_PREVIOUS` (comma-separated base64 keys)
    and `SP_ENCRYPTION_MASTER_KEY_PREVIOUS_FILE` (path to a file with one base64
    key per line). The file wins when both are set, like the current key.
- Each key has a **fingerprint**: the first 8 bytes, hex, of
  `HMAC-SHA256(key, "solidping-kek-fingerprint-v1")`. It identifies a key in logs,
  in the API and in envelopes without revealing it.
- The KEK envelope of a wrapped data key gains a `kid` field holding the
  fingerprint of the key that wrapped it (`{"v":1,"alg":"AES-256-GCM","kid":"…",
  "nonce":"…","ct":"…"}`). The field is optional on read: an envelope without
  `kid` was wrapped by whichever key opens it.
- Unwrapping: try the key whose fingerprint matches `kid`; without `kid`, try the
  current key then each previous key. Wrapping always uses the current key and
  always writes `kid`.
- At startup the server logs the fingerprint of each loaded key, and for each
  fingerprint the number of data keys it wraps. A data key that no loaded key
  opens keeps today's behavior (refuse to start, naming the variable), and the
  message now names the `kid` it needs.

### Re-wrap

- `solidping rotate-master-key` (CLI, against the configured database) and an
  automatic run at startup when previous keys are loaded and some data key is
  not wrapped by the current key.
- In one database transaction: for every `encryption.dek` org parameter and
  `encryption.system_dek`, unwrap with the ring, wrap with the current key,
  write it back. Data keys themselves do not change, so no sealed value is
  touched and the in-memory DEK caches of other processes stay valid.
- Read-back check: after commit, reload every re-wrapped row and open it with the
  current key alone. Any failure aborts with an error (the previous key still
  opens the row, nothing is lost).
- **Fleet gate.** Direct-DB workers open sealed values themselves, so they need
  the new key before any row depends on it. Workers already report their
  version (`ListWorkers`, see `server/internal/app/org_param_seal_gate.go`); they
  also report the fingerprints of the keys they hold. The re-wrap is deferred
  (startup warning, retried every `regions.WorkerLivenessWindow`) while a live
  direct-DB worker does not hold the current fingerprint. A worker on a build
  that predates fingerprint reporting counts as not holding it. Enrolled agents
  do not hold the master key and are not part of the gate.
- Status: `GET /api/mgmt/encryption` (super admin) returns the fingerprints
  loaded by this process, the count of data keys per fingerprint, and whether a
  re-wrap is pending or deferred (and by which workers). Declared in
  `openapi.yaml`.

### Procedure 1: key supplied by the operator (env var or mounted file)

The server never generates or stores the new key; it only uses what it read from
the operator's own configuration. That is what proves the new key is stored
correctly: if the restart in step 2 succeeds, the key was read from the place it
will be read from on every later start.

1. Generate a key (`openssl rand -base64 32`) and store it in the secret store /
   k8s Secret / Docker secret, next to the current one.
2. Restart every server and direct-DB worker with the new key as current and the
   old one as previous. A malformed new key fails this restart while the old key
   is still configured: fix the value and restart, nothing is lost.
3. The server re-wraps once the fleet gate passes (or run
   `solidping rotate-master-key`).
4. When `GET /api/mgmt/encryption` (or the startup log) shows 0 data keys under
   the old fingerprint, remove the previous key from the configuration and restart.
   Keep a copy of the old key only alongside backups taken before step 3.

Removing a previous key while some row still needs it is refused at startup with
the missing fingerprint named, as today.

### Procedure 2: key file generated by the server (`SP_ENCRYPTION_GENERATE_KEY`)

The default container image writes `/data/encryption.key` itself, so the server
can also rotate it itself, with `solidping rotate-master-key --generate` (only
valid when `SP_ENCRYPTION_GENERATE_KEY=true` and the current key comes from
`SP_ENCRYPTION_MASTER_KEY_FILE`). The ordering is what makes a crash at any point
safe:

1. Generate 32 random bytes, write them to `encryption.key.new` (`O_EXCL`, mode
   `0600`), `fsync` the file, `fsync` the directory, read the file back and
   compare.
2. Re-wrap every data key with the new key in one transaction (as above, with
   the read-back check). The new key is durably on disk before any row depends
   on it.
3. Rename `encryption.key` to `encryption.key.previous`, then
   `encryption.key.new` to `encryption.key`, then `fsync` the directory.

At startup, with `SP_ENCRYPTION_GENERATE_KEY=true`, the server loads
`encryption.key`, plus `encryption.key.new` and `encryption.key.previous` when
they exist, into the ring, matching rows by `kid`. Whatever the crash point, every
key some row needs is on disk. Recovery is automatic: a leftover `.new` that wraps
no row is deleted; a leftover `.new` that wraps rows while `encryption.key` is
still the old key completes step 3.

When no data key is wrapped by the `.previous` fingerprint, the server deletes
`encryption.key.previous` and logs it. Before that, the command's output and the
startup log tell the operator to copy `encryption.key.previous` next to older
database backups and to back up the new `encryption.key`.

Replicas sharing the volume: the command takes a database advisory lock (Postgres)
so only one rotates; others pick the new file up on restart. The fleet gate
applies the same way (each replica reports its fingerprints).

`masterKeyEverUsed` / `ensureGeneratedMasterKey` keep refusing to generate a
fresh key over a database that holds wrapped data keys, and now also consider
`encryption.key.new` and `.previous` before deciding the key file is lost.

### Phase 2: data key rotation (for a leaked key plus a leaked dump)

Can ship as a follow-up PR; the spec covers it so the KEK work does not paint it
into a corner.

- `solidping rotate-data-keys [--org <slug> | --system | --all]` generates a new
  data key for the scope and re-encrypts every sealed value under it.
- Sealed envelopes gain a data-key id (`dkid`), the scope keeps the old data key
  under `encryption.dek.previous` until no sealed value uses it, and reads try
  the key matching `dkid` (absent `dkid`: current, then previous).
- Re-encryption walks every sealed location listed in the "What the envelope
  covers" section of `security.md`, in batches, resumable, idempotent. A test
  enumerates the sealed kinds (`sealing_kinds_test.go`) so a new sealed location
  cannot be forgotten.
- Same fleet gate on the worker version that understands `dkid`.
- The docs say plainly that this only stops the old dump's data keys from
  opening the *current* database; the secrets in the dump must be changed at
  their source.

## Non-goals

- KMS / Vault-backed KEK providers (still future work from the original spec).
- Rotating the region keys or agent keys (they have their own rotation,
  `SP_AGENT_REGION_KEYS`, `rotate-key`).
- Rotating `SP_AUTH_JWT_SECRET` (setting a new value already works; it logs
  everyone out).
- Re-encrypting backups.

## Acceptance Criteria

- [ ] `SP_ENCRYPTION_MASTER_KEY_PREVIOUS` and `SP_ENCRYPTION_MASTER_KEY_PREVIOUS_FILE` load extra keys; documented in `security.md` and listed in `envvars.go`.
- [ ] Wrapped data keys carry `kid`; envelopes without `kid` still open; tests for both.
- [ ] Startup logs each loaded fingerprint and the data key count per fingerprint; a missing key names the `kid` it needs.
- [ ] `solidping rotate-master-key` re-wraps every org and system data key in one transaction, verifies each row with the current key alone, and changes no sealed value (test: a sealed check secret, system parameter and TLS asset still open afterwards with only the new key).
- [ ] Automatic re-wrap at startup when previous keys are loaded; deferred while a live direct-DB worker lacks the current fingerprint (test with a fake worker list, like the existing seal gates).
- [ ] `GET /api/mgmt/encryption` returns fingerprints, counts and pending/deferred state; in `openapi.yaml`.
- [ ] `--generate` on a server-generated key file follows the write / fsync / read-back / re-wrap / rename order; a crash test at each step (kill between steps) restarts cleanly with every secret readable.
- [ ] `encryption.key.previous` is deleted only when no data key uses its fingerprint.
- [ ] Postgres advisory lock: two concurrent `rotate-master-key` runs leave one new key, not two.
- [ ] Tests on SQLite and Postgres.
- [ ] `security.md` gets a "Rotating the master key" section with both procedures, the backup caveat and the leak table above, marked with the release that ships it; the "Rotating it requires re-encrypting existing data" line is replaced.
- [ ] Phase 2 (`rotate-data-keys`) either ships in the same batch or is filed as its own spec in `specs/todos/` when phase 1 merges.
