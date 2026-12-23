# Deported Agent Tables

Org-scoped check agents that connect outbound over WebSocket and execute checks
inside a customer's private region. Added in migration `006_v0_5_0`; they replace
the HTTP edge-worker API and its plaintext `spw_` bearer tokens. The database
stores only public keys — no usable agent credential is ever persisted. See
[README.md](README.md) for the full index.

### agents
One row per enrolled agent, hard-scoped to exactly one private region
(`@<region>`, org-relative — the org is `organization_uid`, never part of the
string; see [../conventions/regions.md](../conventions/regions.md)).

| Column | Type | Description |
|--------|------|-------------|
| uid | uuid PK | Primary key |
| organization_uid | uuid | FK to organizations |
| region | text | Org-relative private-region slug (`@<region>`) the agent is bound to |
| name | text | Human-readable agent name |
| ed25519_public_key | text | Base64 Ed25519 identity public key; verifies reconnect signatures |
| x25519_public_key | text | age X25519 recipient (`age1...`) credentials are sealed to |
| description | jsonb | What the agent says it is (`describe` frame, `POST /agent/enroll-device`): `device`, `software`, `checkTypes`, `capabilities`, both lists closed (`models.AgentDescription`). NULL: an agent that predates it, which can do everything (`Agent.Can`) |
| fingerprint | text | Short display fingerprint of the identity key |
| status | text | Lifecycle status (default `active`) |
| last_seen_at | timestamptz | Last WebSocket activity |
| enrolled_at | timestamptz | When the agent completed enrollment |
| revoked_at | timestamptz | When the agent was revoked (NULL if live) |

**No `version` column here on purpose.** An agent's self-reported build
version (spec 2026-08-19-07), like the capabilities the usual agent reports, lives on its
`workers` row (`workers.version`, `workers.capabilities` —
[checks.md](checks.md)) rather than being denormalized onto `agents` — every
enrolled agent already gets a worker row via `ensureWorkerRow`, so one column
covers deported agents and in-cluster workers alike. The API resolves it by
the deterministic worker slug (`agentcrypto.WorkerSlug(agent.uid)`) — see
[../api-specification/agents.md](../api-specification/agents.md).

**Foreign Keys**: `organization_uid` → organizations(uid)

**Indexes**:
- Unique on (ed25519_public_key) where not deleted
- Index on (organization_uid, region) where not deleted
- Index on (status) where not deleted

---

### agent_enrollment_tokens
One-shot enrollment tokens (`spe_` prefix) that bind a future agent to an
(org, region) pair. Only the SHA-256 hash of the token is stored; the row is
consumed atomically at enrollment, so a token is single-use under concurrency.

| Column | Type | Description |
|--------|------|-------------|
| uid | uuid PK | Primary key |
| organization_uid | uuid | FK to organizations |
| region | text | Private region the enrolled agent will be bound to |
| token_hash | text | SHA-256 hash of the `spe_` token; the token itself is never stored |
| expires_at | timestamptz | Expiry of the enrollment window |
| used_at | timestamptz | When the token was redeemed (NULL if unused) |
| used_by_agent_uid | uuid | Agent that redeemed the token (unconstrained column) |
| created_by_user_uid | uuid | User who minted the token (unconstrained column) |

**Foreign Keys**: `organization_uid` → organizations(uid)

**Indexes**:
- Unique on (token_hash) where not deleted
- Index on (organization_uid) where not deleted

---

### org_plugin_types
Plugin check types (`x-` prefix) an org's private-location agents reported on
connect (spec 2026-10-17-05 §18). Kept so the check form, the schema endpoint
and validation of those types work while the agent is offline. Read and written
only under the reporting agent's org; a system agent's report is not stored.
One row per (org, type): the latest report wins. Rows are never pruned.

| Column | Type | Description |
|--------|------|-------------|
| uid | uuid PK | Primary key |
| organization_uid | uuid | FK to organizations |
| check_type | text | Plugin check type, `^x-[a-z0-9]+(-[a-z0-9]+)*$` |
| manifest | jsonb | Plugin name, version, protocol, description, labels, periods, raw JSON Schema |
| created_at / updated_at | timestamptz | |

**Foreign Keys**: `organization_uid` → organizations(uid) on delete cascade

**Indexes**:
- Unique on (organization_uid, check_type)

---

### agent_upgrade_slots
The rolling agent upgrade's per-region slot (spec 2026-11-22-04): the agent
currently asked to upgrade, shared by every server replica. Free once
`released` or past `deadline`; taken with an insert or a compare-and-swap on
`generation`. See [../features/agent-auto-upgrade.md](../features/agent-auto-upgrade.md).

| Column | Type | Description |
|--------|------|-------------|
| region_key | text PK | `<org uid>\|<region>` for an org agent (its region is org-relative), `system\|<region>` for a system agent |
| agent_uid | text | Agent asked to upgrade |
| target_version | text | Server version it should come back on |
| deadline | timestamptz | When the next agent may be asked (10 min after the request) |
| released | boolean | Set when the agent came back on the target version |
| generation | bigint | Bumped on every write; the takeover's compare-and-swap |
| updated_at | timestamptz | |

### agent_upgrade_candidates
Drifted agents currently connected, refreshed by their connection (`seen_at`),
and how many times each was asked to upgrade to `target_version` (reset when
the target changes). The next agent asked has the fewest attempts, then the
oldest row. Deleted when the agent reports the server's version; stale rows are
pruned by the next contender.

| Column | Type | Description |
|--------|------|-------------|
| agent_uid | text PK | Agent |
| region_key | text | Same key as agent_upgrade_slots |
| target_version | text | Server version |
| attempts | integer | Upgrade requests for this target (capped at 3) |
| seen_at | timestamptz | Last refresh by the agent's connection |
| created_at | timestamptz | |

**Indexes**:
- Index on (region_key)

