---
model: sonnet
effort: medium
---

# Stop anonymous registry pulls from making the server download and evict whole agent images

## Problem

Found by the security scan of 2026-12-13 (finding NF2).

- **Severity:** Low. A resource amplification: bandwidth, file-storage writes and S3 request costs.
- **Who can trigger it:** anyone, unauthenticated. The built-in agent image registry (`/v2/...`) has no auth. It only has a per-IP rate limit of 300 requests/min (`server/internal/app/agent_registry_routes.go:18`, `:46-53`).
- **Introduced by:** `771f3cf2b` (#1392), which is not released yet.

The flaw:

- `serveManifest` (`server/internal/agentregistry/registry.go:283-327`) accepts any tag matching `tagPattern` (`:88`).
- For a tag that is not the server's current version, it calls `cacheVersionInBackground` (`:316-318`).
- That runs `cacheVersion` (`store.go:351-380`). It fetches every platform manifest of that version from ghcr.io, records the version, then downloads **every layer of every platform** into the file storage (`ensureBlob`).
- The store keeps only `DefaultKeepVersions = 3` versions besides the current one (`store.go:39`). `pruneLocked` (`store.go:261`) drops the oldest by `AddedAt`, and `deleteDropped` deletes their layers.
- `recordVersion` returns early for an already-recorded version, so a re-requested version does not refresh its `AddedAt`.
- So a client that asks, in turn, for the manifests of four or more old releases (each a ~1 KB GET) makes the server:
  - download full multi-arch images over and over;
  - write them to S3 or the local data volume;
  - delete them again.
- The singleflight on `"version:"+version` only removes concurrent duplicates. It does not stop the cycle.

Impact:

- Sustained inbound bandwidth from ghcr.io.
- Write and delete churn on the file storage, which costs S3 PUT/DELETE requests on SaaS.
- I/O contention on the volume that also holds org attachments.
- The current version is protected from pruning, so agents can still pull. Availability of the image itself is not affected.

## Proposal

Pick the smallest change that removes the amplification:

1. Only cache a non-current version in the background when the request comes from an enrolled agent, or when the version is one of the server's own recent releases. For example, the same minor as the current version, or the previous minor. Other tags are still proxied (redirect to the upstream), without caching.
2. In addition, rate-limit background caching globally: at most one non-current version cache started per hour per process. Skip it when one was started recently.
3. Refresh `AddedAt` (LRU) when a cached version is requested again, so legitimately used versions are not evicted by one-off requests.

Touches `server/internal/agentregistry/registry.go:316` and `store.go` (`cacheVersionInBackground`, `recordVersion`).

## Tests

In `server/internal/agentregistry/store_test.go`, with the existing fake upstream and in-memory store:

- **Regression (fails before the fix):** requesting the manifests of five distinct old versions, twice in turn, triggers at most the allowed number of background caches. Count upstream blob GETs and store writes. Today it downloads every version's blobs on every pass.
- **Positive control:**
  - the current version is still fully cached by `Run`;
  - an allowed old version (previous minor) requested once is cached and then served from the store while the fake upstream is down.
- A re-requested cached version moves to the front of the keep list and is not pruned by one new version.
