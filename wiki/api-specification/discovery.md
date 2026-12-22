# Network Discovery

Discovery of monitorable endpoints by listing checks. Findings land in
`discovered_checks` and can be listed, promoted into real checks, or dismissed.
All routes are under `/api/v1/orgs/:org/discovery` and require auth + org
access; mutating routes additionally require **admin**.

The noun is the **discovered check**, not a host — the `discovered_hosts` table
was dropped in migration 002 and there are no `/discovery/hosts` routes.
Freebox LAN listing is not part of this API either; it lives at
`GET /api/v1/orgs/:org/integrations/freebox/:uid/lan-hosts` (see
[integrations.md](integrations.md)).

## Listing checks

Since v0.73 discovery runs only through **listing checks**: a check of a type
that supports discovery (`lan-scan`, `docker`, `kubernetes`, `freebox_line`)
with `config.discovery.enabled`. Its listings are worker tasks of kind
`check_discovery` (see [worker-tasks.md](../database-model/worker-tasks.md)),
and their findings land in `discovered_checks` with the check as source. The
scan routes (`GET /discovery/types`, `GET|POST /discovery/scans`,
`GET /discovery/scans/:jobUid`, `POST /discovery/scans/:jobUid/cancel`) were
removed in v0.73.0; past scan rows stay listable, promotable and dismissable.

`config.discovery.schedule` is `periodic` (default: lists every `period`, flags
a finding gone after `goneAfter` missed listings) or `manual` (lists only when
asked, never flags anything gone; `period` and `goneAfter` are refused with it).

A `lan-scan` listing runs on an agent of the check's private region that
reports both the `check-discovery` and the `discovery` capabilities (an agent
started with `SP_AGENT_DISCOVERY_ENABLED` and allowed `SP_AGENT_DISCOVERY_CIDRS`).
It probes 128 addresses per slice and draws the org's
`maxDiscoveryAgentAddressesPerDay` per UTC day. Listing error codes, stored on
the check's discovery state: `no_capable_worker`, `quota_exceeded`,
`discovery_disabled`, `discovery_not_allowed`, `egress_refused`,
`FREEBOX_NOT_GRANTED`, `inventory_full`, `check_quota_reached` (automatic
creation stopped at the check quota, the next listing goes on) and
`agent_outdated` (listed, but the agent does not list stopped containers, so
nothing is paused).

### Automatic creation (`docker`)

Two keys of `config.discovery`, accepted only on the types whose
`GET /check-types` entry says `supportsAutoCreate`:

- `autoCreate`: `off` (default), `labeled` (containers with
  `solidping.auto=true` or an explicit `solidping.check.<key>` label) or
  `all` (every container except `solidping.enable=false`). Refused with
  `schedule: manual`, and on a check in several regions.
- `address`: host name or IP of the Docker host. Published ports get an
  automatic check only when their address is known: this one, else the host of
  a `tcp://` connection.

Without a label, `all` waits for a second listing before it creates anything.

Labels read on a container: `solidping.enable`, `solidping.auto`, `solidping.name`,
`solidping.period`, `solidping.check.<key>` (`http://`, `https://` or
`tcp://host:port`). The errors of a label are in `metadata.labelErrors`
(`[{label, code}]`) of the rows of the container, with the codes
`unknown_label`, `invalid_key`, `invalid_url`, `unsupported_scheme`,
`invalid_boolean`, `invalid_name`, `invalid_period`, `truncated`.

Creation happens on the server, when a complete listing closes, through the
same promotion as the button, as a system change. The check goes in the check
group of the source and carries the label `discovery-item: <rowUid>`: a
promotion interrupted between the creation and the mark adopts that check
instead of creating a second one. When its thing is gone the check is paused,
when it is back the check is resumed, unless a person changed `enabled` since:
then discovery leaves it alone.

### GET /api/v1/orgs/:org/discovery/sources
List the listing checks of the org with their discovery state; each carries
`check.schedule` (`periodic` or `manual`). Auth: required.

### POST /api/v1/orgs/:org/checks/:checkUid/discovery/run
"Discover now": queue a listing of the check right away. Auth: admin. Refused
under impersonation (`IMPERSONATION_FORBIDDEN`): a listing may probe from the
customer's own agents.

## Discovered checks

### GET /api/v1/orgs/:org/discovery/checks
List the discovered checks for the org. Auth: required. Returns
`{ "data": [<discoveredCheck>, ...] }`. Each row carries a `source`
discriminator identifying which discovery type produced it, and a `region`
(omitted when the server itself found it, `@slug` when a private region did).
`automatic: true` marks a promoted row whose check a listing created.

### POST /api/v1/orgs/:org/discovery/checks/promote
Promote discovered checks into real checks. Auth: admin. **Bulk and
body-driven** — the selection and the per-item options are in the request body,
not the path; there is no per-uid promote route. A row with a `region` creates a
check pinned to that region (`regions: ["@slug"]`). If the org no longer owns the
region the whole call is refused with `422 DISCOVERY_REGION_UNAVAILABLE` and
nothing is created. Rows without a region keep the default placement.

### DELETE /api/v1/orgs/:org/discovery/checks/:uid
Dismiss (soft-delete) a single discovered check. Auth: admin.

### DELETE /api/v1/orgs/:org/discovery/checks
Dismiss a whole group of discovered checks in one call. Auth: admin. Query: `group` (required), `jobUid` (optional), `region` (optional, default `""` = found by the server itself): only rows of that region are dismissed.
