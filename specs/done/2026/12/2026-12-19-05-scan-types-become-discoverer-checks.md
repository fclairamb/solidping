---
model: fable
effort: high
pr: own
automerge: false
---

# The discovery scans become checks that list: one mechanism for LAN, container, Freebox and Kubernetes discovery

GitHub Issue: https://github.com/fclairamb/solidping/issues/1588 (follow-up: the issue is closed, this spec does not reopen it)

Builds on `specs/done/2026/12/2026-12-19-02-check-listings-as-worker-tasks.md` (spec A), `specs/done/2026/12/2026-12-19-03-discovery-reconciles-promoted-checks.md` (spec B) and `specs/done/2026/12/2026-12-19-04-discovery-from-checks-dashboard-and-docs.md` (spec C), all three on `main` since #1642.

## Source

Florent, design review of #1588:

- 2026-12-18: "the current discovery code will most probably [be] migrated to this code. So keeping the existing logic isn't very important."
- 2026-12-19: he agreed that every discoverer is a check and every listing a worker task of its check, so that there is one way to return results, able to carry thousands.
- 2026-12-19: the number of missed listings before a thing counts as gone is configurable per check, because some devices appear at random.
- 2026-12-19, his answers to the six open questions of the backlog version of this spec: "1. ok 2. maybe we could make it not have a next schedule ? 3. ok 4. ok 5. remove it now, nobody uses it 6. ok".

## Problem

Code facts below are from `main` at `3728e2f` (after v0.72.0, with #1642 merged).

There are two discovery mechanisms:

| | Scans | Listings of a check |
|---|---|---|
| Started by | An admin, by hand, from the Discovery page | The server, once per `discovery.period`, after an up result, or "Discover now" |
| Runs as | A job (`jobs/jobtypes/job_*_discovery*.go`), or a plan job that cuts a LAN range into `discovery` worker tasks (`discoverytask/`) | A `check_discovery` worker task of the check (`listingtask/`) |
| Storage | `UpsertDiscoveredChecks` (`discovery/persist.go`) | `discovery.RecordFindings` |
| Lifecycle | One shot: nothing is ever missing or gone | Seen, missed, gone, dismissed, reconciled |
| Clock and state | None: a scan is a job row | `check_discovery_states`, the period of the check |
| Dashboard | `discovery.*` and `organization.discovery.*` routes, "New scan" | The Discovery section of the check form, "From checks", the page of a source check |

Both write `discovered_checks` with the shared identity since spec A. What remains is two code paths, two UIs, and no way to keep a LAN or a cluster inventory current without clicking.

The scan side is, exactly:

- `server/internal/discovery/scantypes/` (`container`, `freebox`, `kubernetes`, `lan`).
- Six job types: `network_discovery`, `network_discovery_plan`, `network_discovery_agent_plan`, `freebox_lan_discovery`, `container_discovery`, `kubernetes_discovery`.
- `server/internal/discoverytask/`: the worker-task kind `discovery` and its agent executor.
- Four routes, declared in `openapi.yaml`: `/discovery/types`, `/discovery/scans`, `/discovery/scans/{jobUid}`, `/discovery/scans/{jobUid}/cancel`.
- The capability `CapabilityDiscovery`, reported by an agent started with `SP_AGENT_DISCOVERY_ENABLED` and an allow-list `SP_AGENT_DISCOVERY_CIDRS`, and the daily address quota of the organization.

## Decisions

Decided by Florent:

| # | Decision |
|---|---|
| D1 | A LAN range is listed by **one task with a slice per chunk** (the model of spec A). Not one task per chunk. |
| D2 | **No separate one-shot scan.** His direction: a listing check that has no next schedule. |
| D3 | **Rows of past scans stay as they are**, unattached to any check. They can still be promoted or dismissed. |
| D4 | **Freebox: a discoverer on the existing `freebox_line` check.** No new check type. |
| D5 | **The scans are removed now**, in the version that ships the replacements. No deprecation window: "nobody uses it". |
| D6 | The LAN check type is named **`lan-scan`**. |

Assumed, from my reading of his answers. Overrule them in the review of this spec, not during the implementation:

| # | Assumption | Why |
|---|---|---|
| A1 | D2 is a fourth field of the `discovery` object: `"schedule": "manual"` (default `"periodic"`). A manual check lists only on "Discover now". | `enabled: false` already means "stop listing and drop the suggestions", and a sentinel inside the `period` duration is easy to mis-validate. An explicit field shows in the API, the form and the docs. |
| A2 | With `schedule: manual`, `period` and `goneAfter` are refused. | A "Discover now" listing counts no miss (`listingtask/server.go`, the `manual` payload). A manual check therefore never flags anything gone, and a stored value that has no effect would mislead. |
| A3 | A manual check is a snapshot: what it found stays as suggestions until dismissed or promoted, and a promoted check from it is never flagged "Gone from source". | Consequence of A2. It is what a one-shot look at a network wants. Someone who wants things to age out uses `periodic`. |
| A4 | `schedule` is offered for every type that lists, not only `lan-scan`. | One setting, one behaviour. A `docker` check listed on demand is as valid. |
| A5 | D5 retires what is in flight in the migration: pending and running jobs of the six removed types, and `worker_tasks` rows of kind `discovery`, are ended with a reason. | `jobworker` releases a job whose type it does not know instead of failing it (`releaseUnknownJob`), so a queued scan job would be claimed and released forever once the types are gone. |
| A6 | An agent older than this version that still reports `CapabilityDiscovery` is ignored for it. `SP_AGENT_DISCOVERY_ENABLED` and `SP_AGENT_DISCOVERY_CIDRS` keep their names and now govern LAN listings. | The operator's consent to probe a network, and its limits, must not need to be given again, and must not be widened by an upgrade. |
| A7 | `goneAfter` defaults to 4 for `lan-scan` and for the Freebox discoverer, 2 for Kubernetes. | Hosts come and go (D of 2026-12-19). A workload removed from a cluster is gone. |
| A8 | Promoted checks of a `lan-scan` or Freebox finding are `autonomous`. Those of a Kubernetes finding `depends` on the cluster check. | The scan only lists hosts: its own state says nothing about them. A cluster API that is down says something about every workload behind it. |

## Proposal

### 1. The `schedule` setting (D2, A1 to A4)

`checkerdef.DiscoverySettings` gains `Schedule` (`periodic` or `manual`), parsed by `DiscoverySettingsFrom` from `discovery.schedule`. Unknown values are refused. With `manual`, a `period` or a `goneAfter` key is refused with `ErrInvalidDiscovery` and a message that names the conflict.

`listingtask.AfterResult` returns before `start` when the settings say `manual`: nothing is stamped, no task is created. `RunNow` is unchanged. `GET /discovery/sources` and the check response expose `schedule`.

No migration: a manual check has a state row written only by "Discover now".

Dashboard: the Discovery section of the check form gets a "When" choice, "On a schedule" or "Only when I ask". The second hides "List every" and "Gone after" and says that nothing found is ever flagged gone. The page of a source check shows "Listed on demand" where it shows the period.

### 2. The `lan-scan` check type (D1, D6)

A new check type, `lan-scan`, whose config is the range and the port set of today's LAN scan options (`scantypes/lan.go`), validated the same way.

- `Execute` is cheap and probes nothing: it answers up when the range can be scanned where it runs, down with the reason otherwise (agent not allowed to scan, range outside its allow-list, quota exhausted, egress policy).
- `Discover(cursor)` probes one chunk. The cursor is the index of the next chunk; one page is one chunk; the last page has no `Next`. Chunking, concurrency and timeouts are those of `discoverytask/executor.go` today (4,096 addresses a chunk at most, 64 probes at once, 1 second a probe).
- The slice budget becomes a value of the check type (`CheckTypeMeta`): 10 minutes for `lan-scan`, the present 30 seconds for the others.
- A finding is a host, keyed by its address. The suggester returns one suggestion per open port, as `scantypes/lan.go` does today, relation `autonomous`.
- One listing per check and region at a time, as for every listing: the index of spec A is unchanged.

### 3. Permission and limits of a LAN listing (A6)

Nothing is relaxed compared with a scan:

- On an agent, the listing executor runs a `lan-scan` listing only when the agent was started with `SP_AGENT_DISCOVERY_ENABLED` and the range is inside `SP_AGENT_DISCOVERY_CIDRS`. The server creates the task only for a region where a live agent reports both `CapabilityDiscovery` and `CapabilityCheckDiscovery`; otherwise the state says `no_capable_worker`.
- The daily address quota is drawn per chunk in `PrepareClaim`. A listing that exhausts it ends as partial, which counts no miss.
- The egress policy that applies to scans today applies to the listing. Read `web/docs/docs/configuration/egress-policy.md` and `web/dash0/e2e/discovery-egress-policy.spec.ts` first, and keep every refusal they describe.
- The in-process path (a server that scans by itself) keeps the conditions `job_network_discovery.go` has today.

### 4. Kubernetes and Freebox discoverers (D4, A7, A8)

- `kubernetes`: a `Discoverer` on the `kubernetes` check and a `FindingSuggester` that reuses `discovery/kubernetes.go` and `SuggestKubernetesChecks`.
- `freebox_line`: a `Discoverer` that lists the hosts behind the box with the LAN browser of `job_freebox_lan_discovery.go`, and a suggester that reuses what that job suggests today. It needs the same grant: without it the listing fails with the existing `FREEBOX_NOT_GRANTED` reason and the state shows it.
- `container`: nothing to add. The `docker` check with discovery on replaced it in spec A.

### 5. Removal (D5, A5)

In the same PR as the replacements:

- Code: `scantypes/`, the six job types and their files, `discoverytask/`, the scan handlers of `handlers/discovery/` and their four routes, with their entries in `openapi.yaml` and `wiki/api-specification/discovery.md`. No MCP tool starts or reads a scan today (`server/internal/mcp/`), so nothing goes there.
- Dashboard: the `discovery.*` and `organization.discovery.*` scan routes (`index`, `new`, `$jobUid`), `components/shared/freebox-lan-discovery.tsx`, and their locale keys. "New scan" becomes "New listing check", which opens the check form on a type that lists. The Discovery page is then the "From checks" list plus the rows of past scans (D3).
- Migration, a section of the current unreleased file on both engines: end the pending and running jobs of the six removed types and the `worker_tasks` rows of kind `discovery`, with a reason that names this version. Check first that the current migration file is in no tag (`git tag --contains`), and add the next number if it is.
- `discovered_checks` rows are not touched (D3). Rows whose `job_uid` points to an ended or deleted job stay listed, promotable and dismissable: keep `GET /discovery/checks` working without its job.
- Tests: the scan E2E specs (`discovery.spec.ts`, `discovery-promote`, `discovery-region`, `discovery-scan-method`, `discovery-egress-policy`) are rewritten against listing checks or removed with what they covered. No behaviour loses its test without a replacement.

What the removal reaches outside this repository, to state in the PR and the changelog as a breaking change:

- The four scan routes leave the OpenAPI file. The Python and TypeScript SDKs have generated operations for them (no hand-written resource in any SDK); they disappear at the SDK release that follows the server bump. Check the PHP SDK, the Terraform provider and the Ansible collection the same way before merging.
- An agent older than this version keeps working for checks and listings. It no longer receives scan tasks.

### 6. Docs

`web/docs/docs/features/discovery.md`: the scan sections are replaced by the listing check types (`lan-scan`, Kubernetes, Freebox), the `schedule` setting, and a short "Coming from scans" note saying what replaces each scan type and that past results stay. `private-locations.md` and `egress-policy.md` follow. Each new section carries `Since v<the version that ships it>`. French translations are updated in the same PR; in `i18n-manifests/fr.json` update only the entries of the pages whose translation changed, not the whole file (`update:i18n-manifest` rewrites every entry and hides the stale warnings of the others).

## Out of scope

- Sharing one large range between several agents of a region (D1 chose one task). Revisit only if a range proves too slow.
- Attaching the rows of past scans to a listing check (D3).
- New discoverers beyond the four scan types.

## Tests

- The same range gives the same rows through a `lan-scan` listing as the scan gave: capture the scan's output for a fixture range before removing the scan code, and assert the listing against it.
- An agent without `SP_AGENT_DISCOVERY_ENABLED`, or a range outside its allow-list: the check is down with the reason and nothing is probed. Positive control: an allowed range is probed.
- The quota is drawn per chunk, and a listing that exhausts it stops as partial and flags nothing gone.
- `schedule: manual`: an up result starts no listing (positive control: the same check with `periodic` starts one); "Discover now" lists; three manual listings without a thing leave it unflagged; `period` or `goneAfter` with `manual` is refused.
- A host missed fewer than `goneAfter` times by a periodic `lan-scan` is kept, and a promoted check of a host is autonomous.
- Kubernetes and Freebox: the suggestions of a listing equal those of the scan for the same fixture. Freebox without the grant fails with `FREEBOX_NOT_GRANTED`.
- Migration, both engines: a pending job of each removed type and a `discovery` task are ended, a `check_discovery` task and jobs of other types are untouched, and a row of a past scan is still returned by `GET /discovery/checks` and can be promoted.
- `make test-upgrade` from the released versions passes with a scan job left pending in the old database.

## Open questions

None blocks the implementation. Both are assumptions above that change behaviour visible to an admin, so they are worth a look in the review:

1. **A2 and A3**: a manual check never flags anything gone. Alternative: let "Discover now" count misses on a manual check, so that `goneAfter` manual listings without a thing flag it.
2. **A5**: jobs and tasks in flight are ended by the migration. Alternative: let them finish on the old code, which needs the scan code to stay one more version and contradicts D5.

## Closing

The implementing PR body says `Follow-up of #1588` (the issue is closed). Its title is a `feat(discovery)!:` conventional commit, with a `BREAKING CHANGE:` footer naming the four removed routes.
