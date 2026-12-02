---
model: opus
effort: medium
---

# Cap and deduplicate the `region` list of `GET /orgs/:org/sealing-recipients`

## Problem

Found by the security scan of 2026-12-02 (finding BD3).

Severity: Medium. Who can trigger it: any member of an org that has at least one private region, viewer included (the route is a GET on the org chain, `server/internal/app/server.go:1242`). On SaaS that is anyone who sets up a private location in an org of their own.

- `server/internal/handlers/checks/browser_sealing_handler.go:77` splits the `region` query parameter with no cap and no deduplication.
- `server/internal/handlers/checks/browser_sealing.go:461` calls `regions.OwnsPrivateRegion` once per item. Each call runs `GetOrgCustomRegions` (`server/internal/regions/regions.go:387`): one `parameters` query plus a JSON unmarshal of the org's whole region list. The loop stops at the first region the org does not own, but repeating one owned region keeps it going.
- `sealing.RecipientsForRegions` (`server/internal/sealing/sealing.go:330`) then walks the same list. For a region without a shared key it runs `ListActiveAgentsByRegion` once per item, duplicates included.

A request line near Go's 1 MB header budget holds a few hundred thousand repetitions of a short region slug. One request therefore runs hundreds of thousands of sequential queries on one pooled connection, and a few concurrent requests starve the pool for every tenant. Same class as the fixed AG1 (`checkUid` filters, capped by `server/internal/checkfilter`) and BC2.

## Proposal

1. `browser_sealing_handler.go:77`: deduplicate the list and refuse more than a small cap (recommended 50, far above any real check's region count) with `400 VALIDATION_ERROR` naming `region`. Count the commas before splitting, like `checkfilter` does.
2. `browser_sealing.go:461`: load the org's custom regions once (`GetOrgCustomRegions`) and test membership in memory, instead of calling `OwnsPrivateRegion` per item.
3. `sealing.RecipientsForRegions`: deduplicate `privateRegions` before the per-region agent lookup, so another caller cannot repeat it either.
4. Document the cap on the `region` parameter in `server/internal/app/openapi/openapi.yaml`.

## Tests

- `server/internal/handlers/checks`: `GET /sealing-recipients` with the cap + 1 regions answers 400 `VALIDATION_ERROR`. Fails before the fix (200). Positive control: one owned region listed the cap number of times answers 200 with the same recipients as a single occurrence.
- Same package (service): with a counting fake of the regions store, a list of N copies of one owned region reads the custom regions once. Fails before the fix: N reads.
- `server/internal/sealing`: `RecipientsForRegions` with a duplicated region without a shared key calls `ListActiveAgentsByRegion` once for it.
