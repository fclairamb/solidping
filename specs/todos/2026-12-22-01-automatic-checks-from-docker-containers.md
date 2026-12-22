---
model: opus
effort: high
pr: own
automerge: false
---

# Checks created automatically from Docker containers, from their labels or for all of them

Discussion: https://github.com/fclairamb/solidping/discussions/1422

## Source

Dolan, on the SolidPing Discord (2026-12-12), asked for checks created from container labels, on the model of the Traefik Docker provider. Florent agreed in the discussion, and on 2026-12-22 asked for this spec, with one addition: **it must also be possible to take all the containers, even the ones without a label.**

The discussion proposes an external operator that watches `docker.sock` and calls the API. Since v0.73 a `docker` check already lists the containers of its host, from the server or from an agent, and the checks promoted from it follow their source (specs `2026-12-19-02` to `-05`). This spec adds the missing step to that mechanism. No operator, no new service.

## Problem

- A listing only suggests. An admin has to open Discovery and promote each new container by hand.
- Labels are not read: `discovery.DiscoveredContainer` and the facts of `checkdocker/discover.go` have none. A container cannot say what to check, or that it must be left alone.

Four facts of the current code (v0.73, main at `8837490`) that would turn a naive "promote everything" into false alarms or missed outages:

1. **A stopped container looks like a removed one.** `Discover` lists with `All: false`, running containers only. A container that crashes is flagged gone after `goneAfter` listings. If gone paused the check, it would silence the outage.
2. **A published port is often unreachable from the checker.** For a `unix://` host, `dockerHostAddress` (`discovery/suggest.go`) answers `127.0.0.1`. When SolidPing itself runs in a container, that is its own loopback, so every port check would be down from the first run.
3. **An unchanged listing skips the sink.** `recordLast` (`listingtask/server.go`) only touches the rows when the page hash is the same. A promotion done inside `RecordFindings` would never run for containers already listed when the setting is turned on.
4. **A page is refused whole when one finding is over 4 KiB of facts** (`checkerdef.ValidateFindings`). Copying every label of a container into the facts would let one container block the listing.

## Decisions

Decided by Florent:

| # | Decision |
|---|---|
| D1 | Checks are created from container labels (discussion, 2026-12-13, and 2026-12-22). |
| D2 | A mode takes every container, labelled or not (2026-12-22). |
| D3 | A container can ask for automatic checks with `solidping.auto=true`, or name its checks explicitly, several if needed (discussion, 2026-12-13). |

Assumed. Overrule them in the review of this spec, not during the implementation.

| # | Assumption |
|---|---|
| A1 | It lives in discovery, as a setting of the `docker` check. No external operator. |
| A2 | The setting is off by default. Upgrading creates nothing. |
| A3 | SolidPing never deletes a check by itself. When a container is removed, a check created automatically is paused, and resumed if the container comes back. |
| A4 | A stopped container is not a removed one: its check keeps running, goes down, and alerts. |
| A5 | In the "all" mode, a container without a label must be present in two listings before its checks are created, so that a one-off `docker run --rm` creates nothing. |
| A6 | Port checks are created only when the address of the host is known (section 4). |
| A7 | Docker only. The setting is refused on the other types that list. |

## Proposal

### 1. The setting

Two keys in the `discovery` object of a check config (`checkerdef/discovery.go`):

```json
{ "discovery": { "period": "15m", "autoCreate": "all", "address": "192.168.1.10" } }
```

- `autoCreate`: `off` (default), `labeled` or `all`.
  - `labeled`: containers with `solidping.auto=true` or at least one `solidping.check.*` label.
  - `all`: every container, except those with `solidping.enable=false`.
- `address`: the host name or IP on which the published ports are reached from where the check runs. Optional.

Validation, as `VALIDATION_ERROR` on the field `discovery`:

- `autoCreate` other than `off` needs a type with the new `CheckTypeMeta.SupportsAutoCreate` (only `docker`), and a check that runs in one region: with two, each container would get its checks twice.
- `autoCreate` other than `off` is refused with `schedule: "manual"`. A manual listing counts no miss, so nothing would ever be paused.
- `address` is a host name or an IP, without scheme or port.

The admin gate of `validateDiscoveryGate` covers both keys, since it compares the normalized settings. Turning the setting on is the admin's approval for the checks created later. Update `schemas/docker.json` and the OpenAPI schema.

### 2. The labels

| Label | Meaning |
|---|---|
| `solidping.enable=false` | Never suggest nor create anything for this container, in any mode. |
| `solidping.auto=true` | Create the automatic checks (section 4). |
| `solidping.check.<key>=<url>` | One explicit check. Repeat it with another `<key>` for several checks. |
| `solidping.name=<text>` | Name used in place of the container name. |
| `solidping.period=<duration>` | Period of the checks created for this container, at creation only. |

```yaml
services:
  web:
    image: acme/web
    labels:
      solidping.check.home: "http://web:8080/healthz"
      solidping.check.db: "tcp://db:5432"
```

- `<key>` matches `[a-z0-9][a-z0-9-]{0,30}`. It is the item key of the row (`label:<key>`), so changing the URL updates the check, and changing the key makes another check.
- `<url>` is `http://`, `https://` or `tcp://host:port`. Anything else is ignored.
- Explicit labels replace the automatic port checks. The `docker` check of the container is still created.
- A malformed label never fails the listing. The container is handled as if the label were absent, and the row metadata carries `labelErrors`, shown on the suggestions page.

Labels are untrusted input. The suggester builds the config on the server, as today. It accepts only the three schemes above, never a header, a credential or another check type, and the created check goes through the same validation and egress guard as any other.

### 3. The listing

`checkdocker/discover.go` and `discovery/container.go`:

- List with `All: true`. The existing fact `state` tells a stopped container from a running one.
- Add a fact `labels`, holding only the `solidping.*` labels. Values over 512 bytes are dropped. When the facts would exceed 4 KiB, drop labels until they fit and set `labelsTruncated`. A container can never cause its page to be refused.
- `Findings` and `listingtask.Page` gain `includesStopped`, set by this version. An agent older than it lists running containers only and does not send it.

In the sink, for a container that is not running (`exited`, `dead`, `created`, `paused`):

- its existing rows are marked as seen, all the rows of the group, because Docker reports no published port for a stopped container;
- no new row is created.

This changes "gone from source" for every `docker` check that lists: it now means the container was removed, not stopped. The docs say so.

### 4. Which checks are created

For a container without explicit labels:

1. A `docker` check: running, and healthy when the image has a `HEALTHCHECK`.
2. One check per published port, as suggested today, **only when the address is known**: `discovery.address`, or else the host of a `tcp://` endpoint. With a `unix://` host and no `address`, port checks stay suggestions an admin can promote.

An HTTP port check created this way accepts `2XX`, `3XX` and `4XX` (`expected_status_codes`): a root that answers 401 or 404 proves that the service answers. An explicit `solidping.check.*` URL keeps the default status rule of an `http` check. A UDP port gets no automatic check: the suggester maps it to TCP today, which would always fail. Fix that mapping too, so that it is not suggested either.

### 5. Creating the checks

In `listingtask.Server.complete`, after the last page is recorded and the misses are counted, for a listing that is complete (not partial). It works on the stored rows, not on the page, so an unchanged listing is covered (fact 3).

A row qualifies when it is new (not promoted, not dismissed, not missing), was seen by this listing, and matches the mode. Without a label, it must also have existed before this listing started (A5). A listing asked with "Discover now" counts.

- Move the promotion of one row (`promoteOne`, `markPromoted`, `dependOnSource` in `handlers/discovery/service.go`) behind an interface that `listingtask` receives in `Deps`, like `Updater`. There is one promotion path for the button and for this.
- The check gets the region, the labels (`auto-discovery`, `discovery-source`) and the hard dependency on the source that promotion gives today. It is put in the check group of the source, if there is one.
- **No duplicate after a crash.** Creating the check and marking the row are two writes. Every promotion also sets a label `discovery-item=<row uid>`, and a check that already carries it is adopted instead of creating a second one.
- **A slug already taken** (`checks.ErrSlugConflict`): two hosts can both have a container named `web`. Retry with a generated suffix.
- **The quota of the organization is reached**: stop, keep the other rows as suggestions, and set the listing error to a new code `check_quota_reached`. The next listing tries again.
- Another error is stored in `reconcile_error` of the row, and does not stop the others.
- Creation is a system change, with the reason `discovery: created from <source check>`, visible in the events and in the check history.

Because deleting a promoted check dismisses its row, deleting a check created automatically is enough to keep it from coming back. No extra rule.

### 6. When the container goes away

For a check created automatically only. A check promoted by hand keeps the behaviour of v0.73: flagged, never paused.

- At creation, `applied` also stores `"enabled": true`. Its presence is what marks a row as created automatically, so no migration is needed.
- When the row is flagged gone and the listing has `includesStopped`: disable the check, through `UpdateFromDiscovery` extended with `enabled`, with the reason `discovery: container removed`, and store `"enabled": false`.
- When the container is listed again: enable the check and store `"enabled": true`.
- The three-way rule of spec `2026-12-19-03` applies: if the check no longer holds the value discovery stored, a person changed it, and discovery leaves it alone for good.
- An `includesStopped` that is missing means an old agent: flag, never pause. The Discovery card says the agent must be upgraded.
- A check under config-as-code is never touched, as today.

Turning `autoCreate` off keeps the checks and stops creating. They are still paused when their container is removed, as long as discovery stays on.

### 7. Dashboard

In the Discovery section of the check form (`components/checks/form/discovery-section.tsx`), for a type with `supportsAutoCreate`:

- **Create checks automatically**: `Never, only suggest` / `For labelled containers` / `For all containers`.
- With one of the last two, **Address of the Docker host**, with a hint when the host is a socket: "Without it, no check is created for the published ports."
- With `all`, a line under the field: "A check is created for each container of this host, except those with the label `solidping.enable=false`."

On the suggestions page, show the label errors, and an **Automatic** badge on the rows promoted automatically. On the source check's card, show `check_quota_reached` in words. Strings go in every locale.

### 8. Docs

In `web/docs/docs/features/discovery.md`, a section "Create checks automatically" with `Since v<the version that ships it>`: a complete compose example (socket mount, `group_add`, labels), the table of labels, the two modes, why ports need an address, and what happens when a container is stopped, removed or recreated. Link it from the Docker installation page and from the Uptime Kuma migration guide, without comparing products.

## Out of scope

- Kubernetes annotations, LAN and Freebox. The setting is built so that another type can opt in.
- Reacting to Docker events. Creation follows the listing period, 5 minutes at least.
- Turning discovery on by itself at the first start: mounting the Docker socket stays an explicit choice.
- Other settings through labels (channels, escalation policy, thresholds, headers).
- Deleting checks.

## Tests

Table-driven, on SQLite, with the Postgres layer for the queries. The `sleep` source stays the way to test listings without Docker: give it `SupportsAutoCreate` in tests only.

- **Modes.** One labelled container, one without a label, one with `solidping.enable=false`: `off` creates nothing, `labeled` creates the first, `all` creates the first two. The third is not suggested in any mode.
- **All mode, two listings.** A container without a label seen once creates nothing, seen twice creates its check. A labelled one is created at the first listing.
- **Setting turned on with an unchanged listing.** The containers already listed get their checks (fact 3).
- **Labels.** Two explicit checks on one container. A changed URL updates the same check. A bad key, a bad URL and an `ftp://` URL are reported and do not fail the listing. 200 labels on one container do not get the page refused.
- **Stopped, then removed.** Stopped: the row is not gone, its port rows neither, and the check stays enabled. Removed for `goneAfter` listings: the check is disabled. Back: enabled again.
- **Old agent.** A listing without `includesStopped` flags and never disables (positive control: the same listing with it does).
- **A person wins.** A check enabled by hand after discovery paused it is not paused again. One disabled by hand is not enabled when the container comes back.
- **Address.** A socket host without `address` creates only the `docker` check. With `address`, or with a `tcp://` host, the port checks are created on that address.
- **No duplicate.** A failure between the creation and the marking adopts the existing check at the next listing.
- **Slug conflict** between two hosts, and **quota reached** in the middle of a listing: the created checks stay, the others remain suggestions, the error is set, and it clears once there is room.
- **Deleted by hand.** The check is not created again.
- **Gate.** A user below admin cannot set `autoCreate` or `address`, and can still save another field.
- **Playwright.** Set the mode, save, reload. The form at a phone width.

## Open questions

1. **Label format for explicit checks.** Recommended: one label per check, `solidping.check.<key>=<url>`. The discussion sketched one label with a list, `solidping.checks=slug1,http://...,slug2,tcp://...`, but a comma is valid in a URL, and one label per check is how Traefik does it. Worth showing to Dolan before the implementation.
2. **Pause a check whose container was removed.** Recommended: yes, for the checks created automatically only. Without it, each container removed on purpose leaves an open incident. Alternative: only flag it, as for the checks promoted by hand.
3. **Status codes of an automatic HTTP check.** Recommended: accept `2XX` to `4XX`, so that a server error is still down. The discussion proposed to try the usual health paths first, then accept any status. Trying paths means extra requests to each container at each listing, so it is left for later: the label gives the exact path.
