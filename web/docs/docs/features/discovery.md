---
sidebar_position: 15
title: Network Discovery
---

# Network Discovery

Discovery turns what a check's target holds into suggested checks: the
containers of a Docker host, the hosts and open ports of a network range, the
workloads of a Kubernetes cluster, the devices behind a Freebox. It is a
faster start than adding checks one at a time, and it keeps that inventory
current: what appears is suggested, what disappears is flagged gone. Find it
under **Organization → Discovery** in the dashboard
(`/orgs/:org/organization/discovery`).

Discovery is **admin-only**: turning it on for a check, promoting a
discovered check, listing again and dismissing findings all require an
organization admin (or owner). Other members can't reach the page at all: it
lives under the Organization section, which is admin-only end to end.

## Checks that list

*Since v0.73.*

Every discovery source is a check whose type can list. The check itself runs
as usual; its listing runs as a worker task of the check, in every region the
check runs from.

| Check type | Lists | Suggests | Gone after (default) | Promoted checks |
|---|---|---|---|---|
| `docker` | The containers of its Docker host | A `docker` check per container, one check per published port | 2 listings | Depend on the source check |
| [`lan-scan`](./check-types.md#lan-scan) | The hosts of a network range and their open ports | A ping per host that answers ICMP, an HTTP or TCP check per open port | 4 listings | Autonomous |
| `kubernetes` | The Deployments and bare ReplicaSets of its cluster, every namespace the connection can see | Checks on the workloads and their reachable endpoints | 2 listings | Depend on the source check |
| `freebox_line` | The devices the paired Freebox knows behind it, probed like a LAN host | A ping per reachable device, a check per open port | 4 listings | Autonomous |
| [`pterodactyl`](./check-types.md#pterodactyl) | The game servers its Client API key can see on the panel | A `pterodactyl` check per server, and a Minecraft or A2S check on its game port when the egg tells the game | 2 listings | The server check depends on the source check, the game check is autonomous |

A `lan-scan` or Freebox listing only lists hosts: the state of the source
check says nothing about them, so the checks promoted from them are
autonomous. A cluster API that is down says something about every workload
behind it, so the checks promoted from a Kubernetes listing depend on it, as
the checks of a Docker host do.

The `freebox_line` listing needs the same pairing grant as the check: without
it the listing fails with `FREEBOX_NOT_GRANTED` and the listing state of the
check shows it. The `kubernetes` listing uses the cluster connection of the
check.

A `pterodactyl` server check promoted from a panel listing takes the API key
of the panel check, when both point at the same panel URL. A key encrypted in
the browser for a private location cannot be copied: the promotion answers 409
and the server check is created by hand.

To create one, **Organization → Discovery → New listing check** opens the
check form on the chosen type. Any existing check of these types can list
too: turn on the **Discovery** section of its form.

### Discovery settings {#discovery-settings}

Discovery is turned on with the `discovery` key of the check's config:

```json
{
  "cidrs": ["192.168.1.0/24"],
  "discovery": { "schedule": "periodic", "period": "1h", "goneAfter": 4 }
}
```

| Key | Default | Meaning |
|---|---|---|
| `enabled` | `true` when the key is present | Set `false` to keep the settings but stop listing. |
| `schedule` | `periodic` | `periodic` lists once per `period`, after an up result. `manual` lists only on **Discover now**. |
| `period` | `15m` | How often a periodic check lists, `5m` to `24h`. Refused with `manual`. |
| `goneAfter` | Per type (table above) | How many complete listings in a row may miss a thing before it is gone, `1` to `30`. Refused with `manual`. |
| `autoCreate` | `off` | `docker` only: `labeled` or `all` also [creates the checks](#automatic-checks) of the containers. Refused with `manual`. |
| `address` | None | `docker` only: the host name or IP where the [published ports](#docker-host-address) answer. |

**A manual check is a snapshot.** It lists only when an admin clicks
**Discover now** (or calls the API). A listing asked that way counts no miss,
so a manual check never flags anything gone: what it found stays suggested
until it is promoted or dismissed, and a check promoted from it is never
flagged **Gone from source**. That is what a one-time look at a network
wants. For things to age out, use `periodic`. `schedule` is offered for every
type that lists. Since `period` and `goneAfter` would have no effect on a
manual check, sending either with `"schedule": "manual"` is refused with
`400`.

### LAN listings

A `lan-scan` check is cheap to run: its run probes nothing. It is up when the
range can be scanned where the check runs, and down with the reason
otherwise (an agent that does not scan networks, a range outside its
allow-list, an egress policy that refuses private targets). The listing is
what probes the network: one task per check and region, one page per chunk of
128 addresses, 64 probes at a time, one second a probe, at most 10 minutes a
page. A range covers at most 16,777,216 addresses.

- **On a private location**, a LAN listing runs only on an agent started with
  `SP_AGENT_DISCOVERY_ENABLED=true`, and only for a range inside its
  `SP_AGENT_DISCOVERY_CIDRS`: see
  [Scan the location's network](./private-locations.md#scan-the-locations-network).
  The listing waits for such an agent; when the location has none, its state
  says `no_capable_worker`.
- **On the server**, a LAN listing runs where the egress policy allows private
  targets (the self-hosted default). Under an
  [egress policy](../configuration/egress-policy.md#discovery) that refuses
  them (SaaS, or `SP_EGRESS_ALLOW_PRIVATE=false`), the check is down: the
  server does not scan networks, and a private location is the only way to
  list a LAN.
- **Under SaaS**, the addresses a LAN listing probes count against a daily
  limit (`maxDiscoveryAgentAddressesPerDay`, 65,536 per UTC day), drawn chunk
  by chunk. A listing that spends it stops as **Incomplete** (`quota_exceeded`)
  and flags nothing gone. Self-hosted servers have no limit.
- A host must be missed by `goneAfter` complete listings in a row, 4 by
  default, before it counts as gone: devices come and go.

### Coming from scans

The discovery scans of earlier versions are gone since v0.73: a listing
check replaces each of them.

| Scan | Replaced by |
|---|---|
| LAN | A `lan-scan` check on the range, on a private location for a remote network |
| Containers | A `docker` check with discovery on |
| Freebox | Discovery on the `freebox_line` check of the box |
| Kubernetes | Discovery on a `kubernetes` check of the cluster |

A one-time scan is a check with `"schedule": "manual"`. The upgrade ends the
scans that were still pending or running. The rows of past scans stay: the
Discovery page lists them under **From past scans**, and they can still be
promoted or dismissed. The scan routes of the API (`/discovery/types`,
`/discovery/scans` and below) are removed.

## Findings and promoting checks

Discovered things are grouped (by host, container, or Kubernetes workload)
and each group carries source-specific hints: open ports and ICMP
reachability for LAN and Freebox hosts, image, state and health for
containers, and kind, ready and desired replica counts, and reachable
endpoints for Kubernetes.

Within a group you can select individual suggested checks, or select the
whole group, then **Promote selected** to create them as real checks. A check
that has already been promoted can't be selected or dismissed again.
**Dismiss** hides a single suggested check, or an entire group, without
promoting it. The dismissal sticks: later listings do not suggest the thing
again until an admin restores it
(`POST /api/v1/orgs/:org/discovery/checks/:uid/restore`). A thing found twice
is one row: a listing updates the rows it found before.

## Create checks automatically {#automatic-checks}

*Since v0.75.*

A `docker` check that lists can also create the checks of its containers, so
that a new container is monitored without anyone promoting it. It is off by
default, and an admin turns it on in the **Discovery** section of the check
form: **Create checks automatically**.

| Setting | `autoCreate` | Creates checks for |
|---|---|---|
| **Never, only suggest** | `off` (default) | Nothing: an admin promotes the suggestions |
| **For labelled containers** | `labeled` | The containers with `solidping.auto=true` or at least one `solidping.check.<key>` label |
| **For all containers** | `all` | Every container, except those with `solidping.enable=false` |

### A complete example

SolidPing watches the Docker host it runs on. The socket is mounted, and the
container joins the group that owns it (`stat -c %g /var/run/docker.sock` gives
the number, `988` here):

```yaml
services:
  solidping:
    image: ghcr.io/fclairamb/solidping:latest
    ports:
      - "4000:4000"
    volumes:
      - solidping-data:/data
      - /var/run/docker.sock:/var/run/docker.sock:ro
    group_add:
      - "988"

  web:
    image: acme/web
    labels:
      solidping.name: "Acme website"
      solidping.check.home: "http://web:8080/healthz"
      solidping.check.db: "tcp://db:5432"

  db:
    image: postgres:17
    labels:
      solidping.auto: "true"

  scratch:
    image: acme/scratch
    labels:
      solidping.enable: "false"

volumes:
  solidping-data:
```

Then create a `docker` check without a container name (it watches the Docker
daemon itself), turn on **Suggest checks for what this check finds**, and choose
a mode. The same settings in the config of the check:

```json
{
  "host": "unix:///var/run/docker.sock",
  "discovery": { "period": "5m", "autoCreate": "labeled", "address": "192.168.1.10" }
}
```

The names `web` and `db` in the URLs work because SolidPing shares the Compose
network of these services. From elsewhere, use an address that the server, or
the agent of the check's location, can reach.

### Labels

| Label | Meaning |
|---|---|
| `solidping.enable=false` | Suggest and create nothing for this container, in any mode |
| `solidping.auto=true` | Create the automatic checks of this container |
| `solidping.check.<key>=<url>` | One check on this URL: `http://`, `https://` or `tcp://host:port`. Repeat it with another `<key>` for several checks |
| `solidping.name=<text>` | Name used in place of the container name |
| `solidping.period=<duration>` | Period of the checks of this container (`30s`, `5m`), at creation only |

A `<key>` holds 1 to 31 lowercase letters, digits and dashes, and does not start
with a dash. It identifies the check: change the URL and the check is updated,
change the key and it is another check. A label that cannot be used is ignored,
and the suggestions of the source check say which one and why. A URL with
credentials or with a `${...}` reference is refused.

### What is created

- A `docker` check on the container: running, and healthy when its image has a
  `HEALTHCHECK`.
- One check per `solidping.check.<key>` label, or, without any, one check per
  published TCP port. An HTTP check on a published port accepts the `2XX`, `3XX`
  and `4XX` statuses, since a login page or a missing root still proves that the
  service answers. An explicit URL keeps the usual rule of an
  [HTTP check](./check-types.md#httphttps).

In `all` mode, a container without a label must be there in two listings in a
row before its checks are created, so a one-off `docker run --rm` creates
nothing.

Each check depends on the source check, joins its check group, and runs from
its region. The **Automatic** badge marks it in the suggestions, and its history
says which check created it. Deleting it is enough to keep it from coming back.
When the check quota of the organization is
reached, the other containers stay suggestions, the source check says so, and
the next listing goes on.

![A container with its automatic checks and an ignored label](/img/features/discovery-automatic-checks.webp)

### Why published ports need an address {#docker-host-address}

A Docker socket does not say where the published ports answer, and `127.0.0.1`
is the SolidPing container itself. Set **Address of the Docker host** (the
`address` key), a host name or an IP without scheme or port. A `tcp://` endpoint
gives its own host, so the field is only needed to use another one. Without an
address, the published ports stay suggestions an admin can promote. A port
published on the loopback of the host only (`127.0.0.1:8080:80`) stays a
suggestion too.

### When a container stops, goes away or comes back

| The container is | Its automatic checks |
|---|---|
| Stopped or crashed | Keep running, go down and alert |
| Removed, for `goneAfter` listings in a row | Are paused, never deleted |
| Recreated with the same name | Are resumed at the next listing |

Pause or resume such a check yourself and the choice is yours: discovery no
longer changes it. A check promoted by hand is only flagged gone, never paused.

### Limits

- The check must run in one region, and list on a schedule: `manual` never
  sees that a container was removed.
- On a [private location](./private-locations.md), the agent must be as recent
  as this feature. An older one does not list stopped containers: checks are
  created, but never paused, and the source check says that the agent must be
  upgraded.
- A container is seen at the next listing, 5 minutes at the soonest, or on
  **Discover now**.

## From a check

*Since v0.73.*

A check can also list what its target holds. A `docker` check with discovery
on lists the containers of its Docker host, and each running container becomes
suggested checks: a `docker` check on the container, on the same host, and one
check per published TCP port. The listing runs as a worker task of the check, in
every region the check runs from, so a check pinned to a private location lists
from that location's agent, with the credentials the check already uses.

Turn it on with the `discovery` key of the check's config (see
[Discovery settings](#discovery-settings)):

```json
{
  "host": "tcp://10.0.0.5:2376",
  "containerName": "web",
  "discovery": { "period": "15m", "goneAfter": 2 }
}
```

Only an organization admin can add, change or remove the `discovery` key
(403 otherwise). A member who edits another field of the check keeps it as it
is. Only the types that can list accept it: `docker`, `lan-scan`,
`kubernetes`, `freebox_line` and `pterodactyl`.

What a listing finds follows the thing over time:

- **New**: suggested, not promoted yet. A thing renamed at its source keeps
  its rows: a container is known by its name.
- **Promoted**: promoted to a check. For a Docker or Kubernetes source,
  promotion adds a hard dependency of the new check on its source check, so an
  incident on the Docker host rolls up the containers on it. Promote with
  `"relations": {"<uid>": "autonomous"}` to skip the dependency. The checks
  promoted from a LAN or Freebox host are autonomous.
- **Gone**: a promoted thing missed by `goneAfter` complete listings in a row.
  A suggestion that was never promoted is removed instead. A listing that
  failed, was cut short, or was asked with **Discover now** counts no miss, and
  a thing seen again starts from zero. Since v0.75 a stopped container is not
  gone: only a removed one is.
- **Dismissed**: hidden until restored, across every later listing.

Turning discovery off removes the suggestions of the check, keeps the checks
promoted from it and their dependencies, and clears their gone flags. Deleting
the check removes its suggestions, and deleting a promoted check dismisses its
row, so the thing is not suggested again by itself.

### In the dashboard

*Since v0.73.*

**Turning it on.** In the form of a check whose type can list (`docker`,
`lan-scan`, `kubernetes`, `freebox_line`, `pterodactyl`), the **Suggest checks for what this check finds** switch sits after
the target fields. Only an admin can change it; a member sees it read-only and
saves the check without touching it. With the switch on:

- **When**: **On a schedule** (the default) or **Only when I ask** (the
  `schedule` key). The second hides the two fields below and says that
  nothing the check finds is ever flagged gone.
- **List every**: 5 minutes, 15 minutes, 1 hour, 6 hours or 24 hours (the
  `period` key).
- **Gone after**: 1 to 30 listings without the thing (the `goneAfter` key).
  The hint under it gives the time it makes: 2 listings every 15 minutes flag
  a container gone after 30 minutes. Raise it for things that come and go.

A line under the fields says where the check lists from. For a private
location whose agents do not report check discovery, a warning says the
check will not list there until an agent is upgraded or allowed
(`SP_AGENT_CHECK_DISCOVERY_ENABLED`).

![The Discovery section of the check form](/img/features/discovery-check-form.webp)

**The From checks list.** **Organization → Discovery** lists every check with discovery on: one line per check and region, with
where it runs, the last listing (its time and how many things it held), and
the counts of new, promoted and gone suggestions. A line that is not listing
says why (no agent can list, the last listing failed, the organization holds
too many suggestions), and a partial listing reads **Incomplete**. A line
opens the suggestions of its check. **New listing check** opens the check
form on a type that lists. Below the list, **From past scans** holds the
rows found by the scans of earlier versions, while any is left to promote or
dismiss.

**The suggestions of a check.** One page per check, with tabs for **New**,
**Promoted**, **Gone** and **Dismissed**, each with its count. Suggestions are
grouped by thing (a container), one row per suggested check:

- Select rows and **Promote selected**. Each new row carries its relation to
  the source: **Depends on the source** (a hard dependency on the
  source check), or **Autonomous** to skip the dependency.
- **Dismiss** a row, or a whole group: it moves to **Dismissed** and stays
  there across every later listing. **Restore** brings it back to **New**.
- **Discover now** lists again without waiting for the period, and the page
  refreshes when the listing ends. When a listing is still running, it says
  so. **Open check** goes to the source check.

![The suggestions of a check, grouped by thing](/img/features/discovery-check-suggestions.webp)

**The source check's page** carries a **Discovery** card for an admin: the
last listing per region, the counts of things listed, new, promoted and gone,
a link to the suggestions, **Discover now**, and the checks that depend on it,
with their status and, for the ones the source no longer lists, since when.

**A promoted check's page** carries a **Discovery** card: **Found by** links
to the source check, with the relation, when the thing was last seen, and
whether discovery keeps the check in step. When you changed a field discovery
owns, the card says so (**Not updated by discovery: name changed by hand**),
and an update the check refused shows its message.

**Gone from source.** When the thing is gone, a banner on the promoted check's
page names the source and after how many listings it was flagged. The check
keeps running (unless discovery [created it](#automatic-checks): it is then
paused), and the banner goes away if the thing comes back. **Pause** and
**Delete check** act on it, with their usual confirmations. In the checks
list, such a check carries a **Gone from source** badge, and the **Gone from
source** link above the list shows only them. A version discovery wrote shows
in the check's history as made by **Discovery**, with its reason.

### A promoted check follows its source

*Since v0.73.*

A promoted check stays in step with the thing it watches. When a listing finds
the thing changed at its source, a container renamed for instance, discovery
updates the fields it owns on the check:

- the name of the check;
- the config fields that name the thing: `containerName` for a `docker` check,
  `port` for a `tcp` check, `url` for an `http` check, and `host` for a `tcp`
  check when the address of the Docker host is set or a label names it.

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
decide whether to pause or delete it. Only a check discovery
[created by itself](#automatic-checks) is paused. The flag clears by itself when the thing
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

The dashboard shows them (see above). Through the API:

- `GET /api/v1/orgs/:org/discovery/sources`: the checks with discovery on,
  with their `schedule` and their listing state per region (last start, last
  success, error, item count, rows by state).
- `GET /api/v1/orgs/:org/discovery/checks?sourceCheckUid=<uid>&state=new,promoted,gone,dismissed`:
  the rows a check found. Without `state`, dismissed rows stay hidden. With
  `fromScans=true` instead of `sourceCheckUid`, the rows of past scans.
- `POST /api/v1/orgs/:org/checks/:checkUid/discovery/run`: **Discover now**,
  whatever the period, in every region of the check or in the one named in
  `{"region": "..."}`. It answers `202` with the outcome per region:
  `listing_active` when a listing is still running, `no_capable_worker` when
  no agent of the location can list.

A listing state can carry an error: `no_capable_worker` (no agent of the
location reports the `check-discovery` capability; tried again one period
later), `list_failed`, `payload_rejected` (a page was malformed, oversized or
held a duplicate key; nothing from it is stored) and `inventory_full` (the
organization holds 20,000 suggestions; promote or dismiss some). Two errors of
the [automatic creation](#automatic-checks) do not stop the listing:
`check_quota_reached` and `agent_outdated`. A LAN
listing adds `discovery_disabled` (the agent was not started with
`SP_AGENT_DISCOVERY_ENABLED`), `discovery_not_allowed` (the range is outside
`SP_AGENT_DISCOVERY_CIDRS`), `egress_refused` and `quota_exceeded`, and a
Freebox listing `FREEBOX_NOT_GRANTED`.

## API

Full endpoint reference, all under `/api/v1/orgs/:org/discovery/...`:
`GET /sources`, `GET /checks`, `POST /checks/promote`,
`DELETE /checks/:uid` (dismiss), `POST /checks/:uid/restore`, and
`POST /api/v1/orgs/:org/checks/:checkUid/discovery/run`. The generated API
reference documents every request and response schema under the
**Discovery** tag.
