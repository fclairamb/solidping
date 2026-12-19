---
model: fable
effort: high
pr: own
automerge: false
---

# The discovery scans become checks that list: one mechanism for LAN, container, Freebox and Kubernetes discovery

GitHub Issue: https://github.com/fclairamb/solidping/issues/1588 (follow-up, not part of what closes it)

Depends on `specs/todos/2026-12-19-02-check-listings-as-worker-tasks.md` (spec A) and `specs/todos/2026-12-19-03-discovery-reconciles-promoted-checks.md` (spec B).

**This spec is in the backlog on purpose.** Its direction was agreed, its details were not. It must not move to `specs/todos/` before the open questions at the end have an answer from Florent.

## Source

Florent, design review of #1588:

- 2026-12-18: "the current discovery code will most probably [be] migrated to this code. So keeping the existing logic isn't very important."
- 2026-12-19: he agreed that every discoverer is a check and every listing a worker task of its check, so that there is one way to return results, able to carry thousands.
- 2026-12-19: the number of missed listings before a thing counts as gone is configurable per check, because some devices appear at random. This is what replaces a special rule for hosts that are switched off.

## Problem

After specs A and B there are two discovery mechanisms:

| | Scans (today) | Listings of a check (spec A) |
|---|---|---|
| Started by | An admin, by hand, from the Discovery page | The server, once per discovery period, after an up result |
| Runs as | A job (`jobs/jobtypes/`), or a plan job that cuts a LAN range into `discovery` worker tasks (`job_network_discovery_agent_plan.go`, `discoverytask/`) | A `check_discovery` worker task of the check (`listingtask/`) |
| Storage | `UpsertDiscoveredChecks` (`discovery/persist.go`) | `discovery.RecordFindings` |
| Lifecycle | One shot: nothing is ever missing or gone | Seen, missed, gone, dismissed, reconciled |
| Clock and state | None: a scan is a job row | `check_discovery_states`, the period of the check |

Spec A already moved the scan rows to the shared identity and the dismissed state. What remains is two code paths, two UIs, and no way to keep a LAN or a cluster inventory current without clicking.

## Direction

Each scan type becomes a check type (or a capability of one that exists) whose listing is the task of spec A:

| Scan type | Becomes | What the check itself measures | Promoted checks |
|---|---|---|---|
| `container` | The `docker` check with discovery on (spec A). The scan type goes. | The Docker endpoint answers | Depend on it |
| `kubernetes` | A discoverer on the `kubernetes` check (`checkers/checkkubernetes/`) | The cluster API answers | Depend on it |
| `freebox` | A discoverer on a check of the Freebox integration (`checkers/checkfreeboxline/` or a new type) | The box answers | Autonomous: the box only lists the hosts |
| `lan` | A new check type whose only job is to list a range | Whether the scan can run: down when no agent of the region accepts the range | Autonomous |

Then the plan job, the `discovery` task kind, `scantypes/`, the scan routes and the scan pages go, in a version after the one that ships the replacements.

## What is known for the LAN case

- A listing probes up to thousands of addresses. Today: chunks of 4,096 addresses at most, 64 probes at once, 1 second a probe, 10 minutes a chunk (`discoverytask/executor.go`), 4,096 chunks at most a scan (`MaxScanChunks`).
- An agent scans only when its operator set `SP_AGENT_DISCOVERY_ENABLED` and an allow-list, `SP_AGENT_DISCOVERY_CIDRS`, and the organization has a daily address quota. None of this is relaxed: a LAN listing is not covered by the default-on rule of spec A (assumption A1 there), which is for a call to an endpoint the operator already allowed.
- A thing is a host, keyed by its address, with one suggestion per open port.
- The discovery period is the scan period: hours or a day. `goneAfter` defaults to 4 for this type, so a laptop that is off for a weekend is not flagged.
- One page of a listing is one chunk. The cursor is the index of the next chunk.

## Proposal (outline, to complete once the questions are answered)

1. **LAN check type.** Its config holds the range and the port set of today's LAN scan options. `Execute` is cheap: it checks that the range is allowed where it runs and answers up or down with the reason. `Discover(cursor)` probes one chunk. The slice budget of the kind becomes a value of the check type (10 minutes here, 30 seconds for Docker).
2. **Permission.** The executor of spec A, on an agent, runs a LAN listing only under `SP_AGENT_DISCOVERY_ENABLED` and the allow-list. The quota is drawn per chunk in `PrepareClaim`, as the plan job draws it per scan today.
3. **Kubernetes and Freebox.** A `Discoverer` and a `FindingSuggester` each, reusing `discovery/kubernetes.go`, `SuggestKubernetesChecks` and the Freebox LAN browser.
4. **Migration of what exists.** Rows found by a scan keep working as plain rows. Whether they are attached to a check is question 3.
5. **Removal.** `scantypes/`, `job_network_discovery_agent_plan.go`, `discoverytask/`, the scan routes of `handlers/discovery/` and their OpenAPI entries, the scan pages of the dashboard, the docs of the scans. Rows whose `job_uid` points to a removed job stay readable.
6. **Dashboard.** "New scan" becomes "new check of a listing type", with the same options. The "From checks" list of spec C is then the whole Discovery page.

## Open questions

All of them need Florent's answer before this spec is scheduled.

1. **One task with a slice per chunk, or one task per chunk?** One task is the model of spec A and keeps one state per listing. One task per chunk, as today, lets several agents of a region share a large range, and needs the "one active listing per check and region" index of spec A to change.
2. **Does a one-shot scan survive?** An admin who wants to look at a network once, without creating a check that stays. Recommended: no separate mode; a listing check can be created, listed with "Discover now" and deleted.
3. **What happens to the rows of past scans?** Recommended: they stay as they are, unattached, and can still be promoted or dismissed. Alternative: offer to create the listing check from a past scan and attach its rows.
4. **The Freebox case.** A discoverer on the line check, or a dedicated check type for the LAN browser? The first needs no new type; the second keeps a check that measures the line apart from a list of the hosts behind it.
5. **When do the scans go?** Recommended: deprecated in the version that ships the replacements, removed two minor versions later, with the docs saying so. A self-hosted reader may run an older version.
6. **The name of the LAN check type**, which appears in the API, the manifests and the docs.

## Tests (to complete)

- The same range gives the same rows through a LAN listing check as through today's scan (run both in one test before the scan code goes).
- An agent without `SP_AGENT_DISCOVERY_ENABLED`, or a range outside its allow-list: the check is down with the reason, and nothing is probed (positive control: an allowed range is probed).
- The quota is drawn per chunk and a listing that exhausts it stops as partial, flagging nothing gone.
- A host missed fewer than `goneAfter` times is kept, and a promoted check of a host is autonomous.
