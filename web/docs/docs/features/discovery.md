---
sidebar_position: 15
title: Network Discovery
---

# Network Discovery

Discovery scans a network for monitorable hosts and turns what it finds into
suggested checks — a faster start than adding checks one at a time. Find it
under **Organization → Discovery** in the dashboard
(`/orgs/:org/organization/discovery`).

Discovery is **admin-only**: starting a scan, promoting a discovered check,
cancelling a scan and dismissing findings all require an organization admin
(or owner). Other members can't reach the page at all — it lives under the
Organization section, which is admin-only end to end.

Only **one scan can run per organization at a time**; starting a new one while
another is still running or pending is rejected until you stop or wait for
the first to finish.

## Sources

| Source | Scans | Requires |
|---|---|---|
| LAN | One or more CIDR ranges, e.g. `192.168.1.0/24` | Nothing extra |
| Containers | One or more Docker-compatible endpoints (`unix:///var/run/docker.sock` or `tcp://host:2375`) | Nothing extra |
| Freebox | The devices known to a paired Freebox | A granted Freebox integration channel |
| Kubernetes | Workloads and their endpoints in one or more namespaces | A Kubernetes cluster connection |

Freebox and Kubernetes only appear as selectable scan methods once a matching
integration/connection exists.

Under an [egress policy](../configuration/egress-policy.md#discovery) that
refuses private targets (the SaaS default, or `SP_EGRESS_ALLOW_PRIVATE=false`
on a self-hosted server), the server only offers the sources it can run
safely:

| Source | Self-hosted (default) | Private targets refused | SaaS |
|---|---|---|---|
| LAN | Available | Only from a [private location](./private-locations.md#scan-the-locations-network) | Only from a [private location](./private-locations.md#scan-the-locations-network) |
| Containers | Available | `tcp://` only, through the policy | Not offered |
| Freebox | Available | Hosts listed from the box, not probed | Hosts listed from the box, not probed |
| Kubernetes | Available | Public API servers only | Public API servers only |

A source that is not offered is hidden from the scan form, and starting it
through the API answers `403 DISCOVERY_NOT_AVAILABLE`. LAN is the exception:
it stays in the form, and the scan then needs a private location (below).

### LAN scan options

Besides the CIDR list, an **Advanced options** section exposes ports (comma
separated, defaults if left empty), per-probe timeout (e.g. `1s`, `500ms`,
default `1s`), and concurrency (default `64`; the form limits it to `256`,
though this is a UI guardrail rather than a server-enforced ceiling). A range
estimated at more than 4096 addresses shows a warning that the scan may take
hours to days, since large ranges are split into bounded chunks that scan
progressively.

### Kubernetes scan options

Pick a cluster connection and, optionally, a comma-separated list of
namespaces — leave it empty to scan every namespace the connection can see.

Every scan requires confirming *"I confirm I own or have permission to scan
the listed network(s)"* before it can start.

### Running a LAN scan from a private location

A LAN scan runs on the in-process worker (the server host) by default. To scan
a network the server cannot reach, or one it is not allowed to scan, pick a
[private location](./private-locations.md#scan-the-locations-network) in the
**Run from** field of the scan form. The location's agent then does the
probing, inside its own network, and only the ranges its operator allowed.

- Only LAN scans can run from a location. Containers, Freebox and Kubernetes
  always run on the server.
- The picker lists private locations only. A location whose agent does not
  report discovery is disabled until its operator sets
  `SP_AGENT_DISCOVERY_ENABLED=true` on the agent.
- Where the server cannot scan the LAN itself (see the table above), **Server**
  is not offered and a location is required.
- Starting a scan from a location needs an admin membership of the
  organization, and is refused while impersonating a user.
- A server LAN scan and a location scan cannot run at the same time in one
  organization.
- Under SaaS, the addresses scanned from locations count against a daily limit
  (`maxDiscoveryAgentAddressesPerDay`, 65 536 per UTC day). Self-hosted servers
  have no limit.
- The scan page says **Runs from @dc1**, and checks promoted from it run from
  that location.
- If the agent refuses a chunk (range not allowed, discovery disabled), the
  progress card shows the failed chunks with the reason, and a
  `discovery.chunk_refused` event is recorded.

## Lifecycle

A scan moves through `pending` → `running` → `success` or `failed`. While a
LAN scan (the chunked kind) is running, a progress card shows completed vs.
total chunks, plus running counts of groups and checks found so far, and it
can be stopped — queued chunks are dropped before they start, and chunks
already running are actively cancelled (the worker notices within its poll
interval), not left to run to completion. For a scan run from a private
location, the agent stops at its next heartbeat, 30 seconds at most.

## Findings and promoting checks

Discovered hosts are grouped (by host, container, or Kubernetes workload) and
each group carries source-specific hints: open ports and ICMP reachability
for LAN/Freebox, image/state/health for containers, and kind, ready/desired
replica counts, and reachable endpoints for Kubernetes.

Within a group you can select individual suggested checks, or select the
whole group, then **Promote selected** to create them as real checks. A check
that has already been promoted can't be selected or dismissed again.
**Dismiss** hides a single suggested check, or an entire group, without
promoting it. The dismissal sticks: later scans and listings do not suggest
the thing again until an admin restores it
(`POST /api/v1/orgs/:org/discovery/checks/:uid/restore`). A thing found twice
is one row: a scan run again updates the rows it found before.

## From a check

*Since v0.73.*

A check can also list what its target holds. A `docker` check with discovery
on lists the running containers of its Docker host, and each container becomes
suggested checks: a `docker` check on the container, on the same host, and one
check per published port. The listing runs as a worker task of the check, in
every region the check runs from, so a check pinned to a private location lists
from that location's agent, with the credentials the check already uses.

Turn it on with the `discovery` key of the check's config:

```json
{
  "host": "tcp://10.0.0.5:2376",
  "containerName": "web",
  "discovery": { "period": "15m", "goneAfter": 2 }
}
```

| Key | Default | Meaning |
|---|---|---|
| `enabled` | `true` when the key is present | Set `false` to keep the settings but stop listing. |
| `period` | `15m` | How often the check lists, `5m` to `24h`. A listing starts after an up result, once per period. |
| `goneAfter` | `2` for Docker | How many complete listings in a row may miss a thing before it is gone, `1` to `30`. |

Only an organization admin can add, change or remove the `discovery` key
(403 otherwise). A member who edits another field of the check keeps it as it
is. Only the types that can list accept it: `docker` today.

What a listing finds follows the thing over time:

- **New**: suggested, not promoted yet. A thing renamed at its source keeps
  its rows: a container is known by its name.
- **Promoted**: promoted to a check. Promotion adds a hard dependency of the
  new check on its source check, so an incident on the Docker host rolls up
  the containers on it. Promote with `"relations": {"<uid>": "autonomous"}` to
  skip the dependency.
- **Gone**: a promoted thing missed by `goneAfter` complete listings in a row.
  A suggestion that was never promoted is removed instead. A listing that
  failed, was cut short, or was asked with **Discover now** counts no miss, and
  a thing seen again starts from zero.
- **Dismissed**: hidden until restored, across every later listing.

Turning discovery off removes the suggestions of the check, keeps the checks
promoted from it and their dependencies, and clears their gone flags. Deleting
the check removes its suggestions, and deleting a promoted check dismisses its
row, so the thing is not suggested again by itself.

### A promoted check follows its source

*Since v0.73.*

A promoted check stays in step with the thing it watches. When a listing finds
the thing changed at its source, a container renamed for instance, discovery
updates the fields it owns on the check:

- the name of the check;
- the config fields that name the thing: `containerName` for a `docker` check,
  `port` for a `tcp` check, `url` for an `http` check.

It never touches anything else: not the slug (it is in URLs, badges and
manifests), the type, the period, the regions, the labels, nor the
dependencies. Removing the dependency on the source is yours to keep:
discovery never adds it back.

**A field you changed is yours.** Discovery remembers the value it put on each
field. If the check no longer holds that value, someone changed it, and
discovery leaves that field alone for good while it keeps updating the others.
A name given at promotion counts as a change from the first day. Every update
is a version of the check, with the origin `system` and a reason that starts
with `discovery:`. Restoring the version before it is a change of yours, so
discovery keeps the restored value.

**Checks under config-as-code** (the `solidping-managed` label) are never
updated: their manifest owns them, and the next apply would undo the change.

An update the check refuses (its validation fails) leaves the check as it was;
it is tried again when the source changes again.

**Gone from source.** A promoted thing missed by `goneAfter` complete listings
in a row is flagged gone. The check keeps running and keeps its incidents: you
decide whether to pause or delete it. The flag clears by itself when the thing
is listed again.

The single-check route, and the list with `with=discovery`, show it in the
`discovery` object of the check:

```json
"discovery": {
  "sourceCheckUid": "b81d2f47-...",
  "sourceRegion": "@home",
  "relation": "depends",
  "lastSeenAt": "2026-12-19T00:10:00Z",
  "missingSince": null,
  "goneAt": null,
  "reconcileError": null,
  "handEdited": ["name"]
}
```

`goneAt` is set once the check is gone from its source, `reconcileError` says
why the last update was refused (`managed` for a check under config-as-code),
and `handEdited` lists the fields discovery leaves alone. List the checks gone
from their source with `GET /api/v1/orgs/:org/checks?goneFromSource=true`.

### Listings in the API

The dashboard does not show listings yet. Through the API:

- `GET /api/v1/orgs/:org/discovery/sources`: the checks with discovery on,
  with their listing state per region (last start, last success, error, item
  count, rows by state).
- `GET /api/v1/orgs/:org/discovery/checks?sourceCheckUid=<uid>&state=new,promoted,gone,dismissed`:
  the rows a check found. Without `state`, dismissed rows stay hidden.
- `POST /api/v1/orgs/:org/checks/:checkUid/discovery/run`: **Discover now**,
  whatever the period, in every region of the check or in the one named in
  `{"region": "..."}`. It answers `202` with the outcome per region:
  `listing_active` when a listing is still running, `no_capable_worker` when
  no agent of the location can list.

A listing state can carry an error: `no_capable_worker` (no agent of the
location reports the `check-discovery` capability; tried again one period
later), `list_failed`, `payload_rejected` (a page was malformed, oversized or
held a duplicate key; nothing from it is stored) and `inventory_full` (the
organization holds 20,000 suggestions; promote or dismiss some).

## API

Full endpoint reference, all under `/api/v1/orgs/:org/discovery/...`:
`GET /types`, `GET /scans`, `POST /scans`, `GET /scans/:jobUid`, and
`POST /scans/:jobUid/cancel`. The generated API reference documents every
request and response schema under the **Discovery** tag.
