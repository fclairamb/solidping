---
sidebar_position: 44
title: Workers
---

# Workers

*Since the next release.*

During a rolling upgrade, which version does each server node run? The
**Server → Workers** page (super-admins only) lists every live worker of the
instance with the version it reports, the built-in workers of each server node
included.

The same list is available from the API:
`GET /api/v1/system/workers` (super-admin only). It replaces
`GET /api/v1/system/agents`, which is removed: the new route returns the agents
too, with the same version fields.

## Kinds

| Kind | What it is |
|------|------------|
| Built-in | The check worker that runs inside a server node (`solidping serve`). One per node. |
| System agent | A deported agent operated by the platform, owned by no organization. |
| Org agent | A deported agent of an organization's [private location](/features/private-locations). The organization is shown next to it. |

An organization's admins keep seeing only their own agents, on their Private
Locations page. Built-in workers never appear there.

## Reading the version badges

The version column is the same one the private locations page uses, so a
built-in node and an agent are judged the same way:

- **no badge**: the worker runs the same version as the server that answered;
- **Drifted**: it runs another version. During a rolling upgrade the nodes that
  were not restarted yet show it until the upgrade is finished;
- **Pinned**: an agent started with `SP_AGENT_IGNORE_VERSION_DRIFT=true`: the
  server never asks it to upgrade, so its drift is deliberate;
- **Unsupported**: the worker runs a version below the oldest one the server
  still serves in full;
- **Outdated**: the worker runs a version below the minimum the server expects
  (`minVersion` in the API);
- **unknown**: the worker never reported its version.

A worker that has not checked in for a few minutes is marked **Offline**, then
disappears from the list.
