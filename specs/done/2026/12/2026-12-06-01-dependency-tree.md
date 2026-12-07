# Dependency tree: an org-wide, read-only, health-overlaid dependency topology

*Prompted by a feature request on this fork: "Like PagerDuty, a view where I can see the
dependency graph." Reference behaviour: PagerDuty's Service Graph — its data model is **not**
being copied.*

## Scope, stated up front

Build a new **read-only** page at `/orgs/$org/dependency-tree` in `web/dash0` that renders the check
dependency topology as a graph, with a live health overlay, click-through to checks, focus/expand
at scale, and a right-side detail panel.

Decisions, settled before implementation (each justified below):

- **Name:** "Dependency tree" (sidebar label + page title) — owner's call, taken 2026-12-06.
  "Dependencies" alone is the label that already failed; "Topology" is jargon. Terminology caveat
  to keep in mind: a check may have several parents, so the topology is a DAG, not a tree. The
  label stays "Dependency tree" by decision; the UI must not lean on tree language (no "expand
  branch", no single-parent assumptions) so the mismatch never surfaces as a wrong promise.
- **Layout:** hand-rolled layered SVG (Sugiyama-style), **no new dependency**. The topology is a
  guaranteed DAG (`assertNoCycle`, [`service.go:465`](../../server/internal/handlers/checkdependencies/service.go#L465)),
  and the CSP forbids `eval`/`new Function`, so we do not add a graph library we cannot audit.
- **Data:** extend `GraphNode` in `GET /api/v1/orgs/{org}/dependencies` (additive JSON only), fix
  the N+1 load, add one batched open-incident query. **No new endpoint.**
- **Isolated checks:** included only with `?includeIsolated=true` (default `false`, preserving the
  existing contract and CLI output).
- **Open-incident flag:** **in v1**, with a rollup-child distinction, via one batched query.
- **Read-only:** node click opens a detail panel with an "Edit dependencies" *link* to the check
  edit route. Dependencies stay edited there.

## Problem

When a core service fails, every check built on it goes down at once, and the dashboard shows a
wall of red. The per-check **Dependencies** card
([`dependencies-card.tsx`](../../web/dash0/src/components/checks/dependencies-card.tsx)) answers
"what does *this* check depend on?" one check at a time, at the moment the operator is already
looking at that check. It does **not** answer the operator's actual question during an outage:
*"what is the shape of this system, and where is the root of the cascade?"* That is a topology
question, and it cannot be answered by paging through N detail cards.

**This is not the deleted page.**
[`2026-09-16-10-remove-dependencies-page.md`](../done/2026/09/2026-09-16-10-remove-dependencies-page.md)
removed a flat `parent → child` edge *table* that "draws no graph" and "answers no question anyone
had". A health-overlaid graph is a different product: the deleted page answered "list the edges";
this page answers "show me the system and what is red, and where it started". The deletion spec's
own words are the test — the table answered no question *because* it was an unreadable edge list.

**Discoverability is planned, not hoped for.** The deleted page's failure was a one-word label with
no explanation. This spec fixes all four entry points:

1. Sidebar label **"Dependency tree"** with a `Network` icon, in the Monitoring group.
2. A one-line purpose line on the page: *"How checks depend on each other — see what is up and
   where a failure started."*
3. A CommandMenu entry.
4. A docs page (`web/docs/docs/features/dependency-tree.md`) linked from the page header, as other
   feature pages do.

Note: `nav.json` still carries an orphaned `"dependencies"` key from the deleted page. Reuse or
remove it in step 7, in all five locales.

## Resolved design decisions

### 1. Layout engine: hand-rolled layered SVG

**Choice:** hand-rolled, dependency-free. Justification: (a) the topology is a guaranteed DAG — a
DFS with a depth cap runs on every edge create; (b) no graph/layout library exists today (only
Recharts), and adding one means auditing browser-run layout code under a CSP that forbids
`eval`/`new Function` ([`web/dash0/AGENTS.md`](../../web/dash0/AGENTS.md)); (c) a layered layout is
~200 lines for a DAG and is deterministic, testable and pure.

Algorithm, in a new pure module `web/dash0/src/lib/dependency-tree-layout.ts` (no React, unit
testable). Reuse the existing adjacency helpers in
[`lib/dependency-graph.ts`](../../web/dash0/src/lib/dependency-graph.ts) where they fit:

1. **Cycle safety net first.** Kahn's algorithm over the edge list. If a cycle survives in the DB
   (a row predating the guard, or hand-written SQL), drop one deterministic back-edge (lowest
   `edge.uid` lexicographically) and set `cycleDetected` on the layout result so the UI can show a
   warning banner. The layout must never run on a cyclic input.
2. **Layering (longest path from roots).** Roots = indegree 0. `layer(n) = 0` for roots, else
   `1 + max(layer(parents))`, in one topological pass. Each disconnected component gets its own
   root at layer 0.
3. **Within-layer ordering (barycenter).** Start each layer ordered by name (deterministic
   tie-break); sweep top-down ordering by the mean position of parents, then bottom-up by children;
   at most 4 passes. Standard Sugiyama heuristic, no solver.
4. **Geometry.** Layer → x (left→right, fixed `LAYER_GAP`), slot within layer → y (`NODE_GAP`),
   fixed-size node box. Node overlap is impossible by construction — every node owns a distinct
   grid slot.
5. **Edges.** Orthogonal 3-segment path with rounded corners from the parent's right edge to the
   child's left edge, routed outside node boxes; hard = solid, soft = dashed.
6. **Degenerate cases.** 0 nodes or no edges → empty state. 1 node → centred. Many roots → stacked
   vertically in layer 0. Very wide layer → the canvas grows; pan/zoom covers it. Disconnected
   components → separate blocks with a visible gap and a "disconnected" count in the header.

### 2. Scale and interaction model

The graph endpoint returns every edge-linked check; the checks list's 100-row clamp
([`checks/handler.go:396-411`](../../server/internal/handlers/checks/handler.go#L396-L411)) is on
the HTTP list handler, not on this query. The page must **not** page the list endpoint.

- **Default view:** roots plus their first **3 levels**; deeper nodes collapse into a per-node
  "+N hidden" affordance.
- **Focus mode:** focus action on a node re-renders to that node's ancestors and descendants (2
  levels each way), dims unrelated nodes to 30% opacity, pins the node. "Clear focus" restores.
- **Pan/zoom:** pointer-drag pan, wheel/trackpad zoom, `+` / `−` / "Fit" buttons. Net-new — no
  zoom/pan canvas exists — so a small `GraphCanvas` component is added to the design reference.
- **No minimap in v1.** Pan/zoom, Fit and focus cover 200 nodes; a minimap is real work for the
  rare 1000-node org.
- **50 nodes:** full render. **200 nodes:** default collapse keeps ~40–80 visible; "Expand all"
  asks once above 150 nodes. **1000 nodes:** default to roots only; "Expand all" refuses above 500
  visible nodes and points at filters/focus/search; the fallback table still lists everything.

### 3. Additive JSON contract (no new endpoint)

`GET /api/v1/orgs/{org}/dependencies` gains the optional query param `includeIsolated` (bool,
default `false`). `GraphNode`
([`service.go:125-129`](../../server/internal/handlers/checkdependencies/service.go#L125-L129))
gains:

| Field | Type | Notes |
|---|---|---|
| `status` | string | `up\|down\|warning\|degraded\|stale\|validating\|created\|unknown` |
| `statusChangedAt` | string (RFC3339, optional) | |
| `type` | string | `http`, `tcp`, … |
| `checkGroupUid` | string (optional) | |
| `enabled` | bool | not `omitempty` — `false` must be explicit |
| `openIncident` | bool | an active incident exists for this check |
| `incidentRolledUp` | bool | that incident is a rollup child / paging-suppressed |

Every new field is additive: `uid`/`slug`/`name` and all edges are unchanged, so the generated
client, the OpenAPI schema and `sp checks deps` keep working.

**Where the values come from.** `Graph()` already loads full `*models.Check` rows through
`loadChecks` and then throws everything but `{uid,slug,name}` away
([`service.go:617`](../../server/internal/handlers/checkdependencies/service.go#L617) →
[`checkRefs` `service.go:342-347`](../../server/internal/handlers/checkdependencies/service.go#L342-L347)).
`loadChecks` is an N+1 loop of per-UID `GetCheck` calls
([`service.go:314-342`](../../server/internal/handlers/checkdependencies/service.go#L314-L342)).
In the `Graph` path, replace it with the existing batched `GetChecksByUIDs`
([`postgres.go:1956`](../../server/internal/db/postgres/postgres.go#L1956), chunked at
`checksByUIDsChunkSize = 500`, [`postgres.go:1950`](../../server/internal/db/postgres/postgres.go#L1950)) —
`status`/`statusChangedAt`/`type`/`checkGroupUid`/`enabled` then come for free. `loadChecks` stays
for the per-check paths (`ListForCheck`, `Update`) where N ≤ 2.

**Open-incident flags** come from one new batched query —
`ListOpenIncidentFlagsByCheckUIDs(ctx, orgUID, checkUIDs) map[string]IncidentFlag`: a single
`GROUP BY check_uid` over `incidents` filtered to `state = 'active' AND deleted_at IS NULL`, with
`incidentRolledUp = (caused_by_incident_uid IS NOT NULL OR paging_suppressed)`
([`incident.go:123-126`](../../server/internal/db/models/incident.go#L123-L126)). One query, no
per-node round trips.

**Isolated checks.** Default `false` keeps today's semantics (nodes = checks in ≥1 edge) and keeps
`sp checks deps` output stable. `includeIsolated=true` unions the org's checks (DB-level, not the
100-capped HTTP list) into the node set with zero edges, surfaced in the UI as a "Show disconnected
checks" toggle — off by default, disabled above 200 nodes.

### 4. Health semantics

Colour is never the only signal — a glyph always accompanies it (see Accessibility):

- `up` — green fill, no glyph.
- `down` — red fill + `!` glyph (root-cause candidate).
- `warning` / `degraded` — amber fill + `!`.
- `stale` — grey outline, hollow fill + "no data" glyph (silence, not failure).
- `created` / `validating` — dashed blue/grey outline, hollow: new, not yet reporting.
- `unknown` — grey outline, hollow.
- `openIncident && !incidentRolledUp` — thick solid red ring: this node is the root of an open
  cascade.
- `openIncident && incidentRolledUp` — thin dashed red ring: down, but paging-suppressed / rolled
  up under another node. **This is the distinction the whole feature exists for.**

### 5. Detail panel (right side)

Opened by node click and by keyboard Enter. Read-only, reusing the `Sheet` primitive:

- Name (link), status badge, check type, check group (link), enabled badge, `statusChangedAt`
  (relative).
- "Open check" → `/orgs/$org/checks/$uid`.
- "Edit dependencies" → `/orgs/$org/checks/$uid/edit?section=dependencies`.
- "Open incidents" → `/orgs/$org/incidents?checkUid=$uid` (existing filter,
  [`incidents/handler.go:93`](../../server/internal/handlers/incidents/handler.go#L93)).

**Out of the panel in v1:** on-call/escalation attribution — it needs a separate roster fetch per
node, and the panel's job is *where is the root cause*, not *who is on call*.

### 6. Filters (client-side over the already-fetched payload)

**In v1:** status (multi), check type, check group, edge kind (hard/soft), search (name/slug). All
as URL search params, no backend changes.

**Explicitly out:** labels-as-sections, region, incident-state filter, grouping nodes by group.

### 7. Accessibility

- **Keyboard:** every node focusable; tab order follows layer order; arrow keys move focus
  (Left/Right across layers, Up/Down within a layer); Enter opens the panel; Esc closes it; focus
  ring always visible; tab order reaches the panel's links and returns to the canvas.
- **Screen-reader / no-SVG fallback:** a table listing every node, its status and its edges — the
  same data as the graph. This table doubles as the mobile view, so it is tested, not dead code.
- **Reduced motion:** `prefers-reduced-motion` disables transitions and the pulse on down nodes.
- **Colour independence:** status is carried by the glyph and by the fallback table's text.

### 8. Mobile

Below `md`, the SVG is hidden and the page renders the fallback table as a grouped, indented tree
(roots → descendants, status glyph + name per row, tap opens the detail panel as a bottom `Sheet`).
No pan/zoom on phones — the list is the faster answer at 375×667. Touch targets ≥ 40px.

### 9. Live updates

The page uses `useLiveSubscription({ entity: "checks" })` **and** `{ entity: "incidents" }`
([`LiveEventsContext.tsx:643`](../../web/dash0/src/contexts/LiveEventsContext.tsx#L643)). The graph
query key must be registered in `DEFAULT_QUERY_ROOTS`
([`LiveEventsContext.tsx:198-237`](../../web/dash0/src/contexts/LiveEventsContext.tsx#L198-L237))
under **both** the `checks` and `incidents` kinds — but **not** under `results`, per the deliberate
volume guard ([`LiveEventsContext.tsx:149-165`](../../web/dash0/src/contexts/LiveEventsContext.tsx#L149-L165)):
per-run result hints must never refetch an org-wide payload.

### 10. i18n and nav touchpoints

- New namespace `web/dash0/src/locales/{en,fr,de,es,zh}/dependency-tree.json`: title, purpose line, filters,
  focus/expand/clear, show-disconnected, hidden count, panel labels, empty state, cycle warning,
  a11y table label, live/degraded indicator.
- `nav.json` ×5 (add `dependencyTree`, resolve the orphaned `dependencies` key) and `command.json` ×5.
  `locale-parity.test.ts`, `translated-defaults.test.ts` and `untranslated-values.test.ts` enforce
  parity.
- `AppSidebar.tsx`: item in the Monitoring group and extend the literal `NavItem.path` union
  ([`AppSidebar.tsx:63-95`](../../web/dash0/src/components/layout/AppSidebar.tsx#L63-L95)).
- `CommandMenu.tsx`: page entry
  ([`CommandMenu.tsx:59-69`](../../web/dash0/src/components/CommandMenu.tsx#L59-L69)).
- New `GraphCanvas` primitive plus the panel/empty-state patterns go into
  `web/dash0/src/routes/orgs/$org/design-reference.tsx` (registered in its `SECTIONS` array and
  rendered in the body) — the repo rule for any new primitive.

## Out of scope (scope guard)

- Editing in the graph: no drag-to-connect, no add/remove edge, no inline rename.
- Business-service entities, check-group aggregate nodes, label-based sections.
- Embedding the graph in an incident page; this is an org page.
- Graphviz/PNG/SVG export, sharing, minimap, auto-clustering.
- Escalation/on-call attribution in the panel.
- Any new endpoint, or any change to the per-check dependency endpoints.

## Acceptance criteria (owner's terms)

1. An org with A→B→C renders 3 nodes and 2 edges; the header carries the purpose line.
2. A check flipping to `down` turns its node red **within 10s without a reload**; a check that
   stays `up` stays green (positive control).
3. A rollup child incident renders the child with a dashed red ring and the parent with a solid red
   ring.
4. The page renders at **375×667** with no horizontal scroll: graph replaced by the grouped list,
   panel opens as a bottom sheet.
5. **No node overlaps** at 200 nodes (asserted over bounding boxes in vitest).
6. A cycle seeded directly in the DB renders the warning banner and terminates — no infinite loop,
   no stack overflow.
7. Tab order reaches the detail panel and returns; arrow keys move focus; `prefers-reduced-motion`
   stops the pulse.
8. `GET /api/v1/orgs/{org}/dependencies` keeps `uid`/`slug`/`name` and every edge exactly as
   today, adds the new node fields, and `sp checks deps` still runs.
9. `?includeIsolated=true` returns edge-less checks; the default does not.
10. Node loading is batched: a Go test asserts the graph path uses `GetChecksByUIDs` (or that the
    query count does not grow with node count).

### Test files to add

- `server/internal/handlers/checkdependencies/service_graph_test.go` — additive payload contract,
  `includeIsolated` on/off, open-incident/rollup flags (seed incidents), batched load.
- Batched incident-flag query test (same file or `db/postgres/..._test.go`).
- `web/dash0/src/lib/dependency-tree-layout.test.ts` — layering, barycenter ordering, no overlap,
  cycle safety net, degenerate cases (0 / 1 / no edges / many roots / disconnected).
- `web/dash0/e2e/dependency-tree.spec.ts` — seed via the UI helpers in
  [`check-dependencies.spec.ts`](../../web/dash0/e2e/check-dependencies.spec.ts), assert node/edge
  counts, panel click-through, the down-check-turns-red case **with a positive control**, and the
  375×667 degradation. Side-car recipe, never the `:4000` devloop
  ([`wiki/testing/local-e2e.md`](../../wiki/testing/local-e2e.md): `PORT=4300`,
  `E2E_BASE_URL=http://localhost:4300/d/`, `CI=true`).

## Implementation plan (ordered; each step commits cleanly)

1. **Backend payload + batching.** Extend `GraphNode`, rewrite `Graph()` onto `GetChecksByUIDs`,
   add `includeIsolated`, add `ListOpenIncidentFlagsByCheckUIDs`.
   Verify: `cd server && make test && make lint`.
2. **OpenAPI + generated client.** Hand-edit
   [`openapi.yaml`](../../server/internal/app/openapi/openapi.yaml) (graph schema ~3407-3430, plus
   the `includeIsolated` param), then `cd server && go generate ./pkg/client/...`, then
   `make build-docs copy-docs` (docs artifacts under `docsres/` are build output, untracked —
   never hand-edit them). Verify: `make build`.
3. **Layout module (pure).** `web/dash0/src/lib/dependency-tree-layout.ts` + its test.
   Verify: `cd web/dash0 && bun run test:unit`.
4. **`GraphCanvas` primitive.** pan/zoom/fit, keyboard nav, SVG nodes/edges + design-reference
   entry. Verify: `bun run lint`.
5. **Page + data hook.** `web/dash0/src/routes/orgs/$org/dependency-tree.tsx`, extend
   `useDependencyGraph` in [`api/hooks.ts`](../../web/dash0/src/api/hooks.ts) (pass
   `includeIsolated`, type the new fields), register the query key in `LiveEventsContext.tsx`.
6. **Panel, filters, fallback table.** Reuse `Sheet`/`Badge`/`SegmentedControl`/`Select`; filters
   as URL search params.
7. **i18n + nav + CommandMenu + design reference.** `dependency-tree.json` ×5, `nav.json` ×5 (incl. the
   orphaned `dependencies` key), `command.json` ×5, `AppSidebar.tsx`, `CommandMenu.tsx`.
   Verify: `bun run test:unit` (locale parity).
8. **Docs.** New `web/docs/docs/features/dependency-tree.md` (the authoritative source — `docsres/`
   is generated), linked from the page header, and a cross-link from
   [`check-dependencies.md`](../../web/docs/docs/features/check-dependencies.md).
9. **E2E.** New spec + full dash0 suite; `bun run lint:e2e && bun run typecheck:e2e`, then the
   side-car run.

## Decisions taken (2026-12-06)

1. **Name:** "Dependency tree" (owner's choice). Route `/orgs/$org/dependency-tree`, i18n namespace
   `dependency-tree`, docs title "Dependency tree". Caveat recorded in Scope: the topology is a DAG,
   so the UI must not assume a single parent anywhere.
2. **Audience:** ungated — every org member, like the checks list it extends.
3. **Rollup-child flag:** `incidentRolledUp` is in v1 (root-cause ring vs rolled-up ring).

## Implementation status (2026-12-06) — branch `feat/service-graph`

Shipped in 10 commits on top of `main` @ `543b4790`:

| Commit | Scope |
|---|---|
| `7314d2a2` | backend payload + batched node load (N+1 removed) + batched incident flags (both dialects) + `includeIsolated` + OpenAPI + generated client |
| `0ec50896` | pure layout module (`lib/dependency-tree-layout.ts`) + tests |
| `72b7c159` | page, SVG canvas, mobile/a11y fallback table, live wiring, `dependencyTree` namespace in 5 locales |
| `1fb7e30d` | detail panel, filter bar, sidebar + command palette, design-reference sections |
| `93088709` | Playwright spec |
| `165580ac` | docs page + cross-link from `check-dependencies.md` |
| `14313c3b` | node `<title>` tooltip, viewport-aware canvas height |
| `42e72fc4` | e2e isolation (per-test markers + `?q=` filter) |

### Acceptance criteria — verified state

| # | AC | Status |
|---|---|---|
| 1 | chain renders 3 nodes / 2 edges + purpose line | ✅ e2e (7 nodes / 6 edges, exact) |
| 2 | down check turns red ≤10s without reload, positive control | ✅ e2e |
| 3 | rollup child = dashed ring, parent = solid ring | ⚠️ **split**: the solid root-cause ring is covered in e2e (declared incident); the rolled-up ring is covered in Go (`dbcontract` flags group) — a declared incident does not set `caused_by_incident_uid`, so e2e cannot produce it without faking DB rows |
| 4 | 375×667 readable | ✅ e2e (no horizontal scroll, list instead of SVG, row tap opens sheet) |
| 5 | no node overlaps at 200 nodes | ✅ vitest (pairwise rectangle disjointness) |
| 6 | cyclic input renders a warning and terminates | ✅ vitest (`cycleDetected`, terminates) |
| 7 | keyboard nav, reduced motion | ⚠️ **partial**: Enter/Escape and the panel's tab order are e2e-covered; arrow-key layer traversal and `prefers-reduced-motion` are implementation-only (no test) |
| 8 | response is additive; `sp checks deps` unaffected | ✅ Go tests + `pkg/cli` test; verified live with curl |
| 9 | `?includeIsolated=true` returns edge-less checks | ✅ Go tests + verified live |
| 10 | node load is batched | ✅ Go test (zero per-UID `GetCheck` on the graph path) |

### Deviations from the plan (all deliberate)

- **Focus mode excludes** unrelated nodes instead of dimming them to 30% (spec §2). Strictly stronger visually; the dimming variant would need a second opacity scale that competes with the disabled-check opacity.
- **Canvas height** is `clamp(420px, calc(100dvh - 380px), 760px)` on desktop rather than a fixed `600px`, so the page does not scroll at 1440×900 (measured: 980px page → 900px).
- **"Fit" is automatic**: the `viewBox` is the layout's bounding box with `preserveAspectRatio="xMidYMid meet"`, so the whole graph is visible on load; the Fit control resets pan/zoom to that state. Verified by measurement (`getBBox` vs `viewBox`, `offCanvasNodes: 0`) rather than by eye.
- **e2e seeds through the API** (checks + edges) instead of the check-creation UI used by `check-dependencies.spec.ts`: seeding 7 checks through forms costs ~30s per test and buys no coverage the existing spec already has. Each test still drives the page's own search filter and asserts uid-mapped node/edge counts.
- **Filter UI**: status filtering uses the existing `FacetedFilter` primitive; the rest are `Select`/`SegmentedControl`/debounced search.

### Bugs found and fixed during implementation

1. Pointer capture on the canvas container retargeted `pointerup`/`click`, so clicking a node never opened the panel (keyboard worked, mouse did not).
2. `useTranslation("dependency-tree")` vs the registered namespace `dependencyTree` — every string on the page rendered as a raw key. Not catchable by `tsc` or vitest; the Playwright run caught it.
3. The first e2e version asserted **global** node counts, so it passed alone on a fresh DB and failed in the combined CI-style run once another spec had seeded checks. Now every test scopes itself with a unique marker + the `?q=` filter.

### Known environment note

`cd web/dash0 && bun run lint` is **red on `main`** (32 errors in untouched files: `components/checks/form/types/*`, `feedback/*`, `response-time-chart`, `CommandMenu`). Every file this feature touched lints clean; the pre-existing failures were left alone. `make lint` on the backend is green.

## Revision (2026-12-07): layout engine replaced with ELK, direction flipped to top→bottom

The hand-rolled layered layout in the first implementation (section 1 above) was **removed**. Two
defects it could not be talked out of, both visible to the owner on a 7-node graph:

1. **Edges crossed each other.** Its orthogonal routing shared one riser x per inter-layer gap, so
   bundled edges overlapped into a single thick line and long edges read as detached horizontal
   rails. Crossing minimisation was a barycenter heuristic with no tie-breaking against bundles.
2. **Wrong direction.** PagerDuty (the reference) flows top→bottom; left→right made wide check
   cards read as horizontal bands rather than tiers.

Now: **ELK** (`elkjs`, `elk.algorithm: layered`, `elk.direction: DOWN`, `elk.edgeRouting: ORTHOGONAL`,
`NODES_AND_EDGES` model order), imported dynamically so it is a route-level chunk
(`elk.bundled` ≈ 453 KB gzip) and never downloaded by the dashboard or the checks list. The page
and canvas contract (`LayoutResult`) is unchanged; the module is now a ~250-line adapter, and
`useDependencyTreeLayout` awaits it off the render path.

Measured on the live page (7 nodes / 8 edges, sampled from the rendered SVG paths):

| | hand-rolled | ELK |
|---|---|---|
| edge×edge crossings | rails/overlaps (shared risers) | **0** |
| edge×node crossings | 0 after the waypoint fix, 3 before | **0** |

The 11-node/15-edge fixture used during evaluation scores 3 edge×edge (the graph's crossing number
is non-zero) and **0 edge×node**.

Consequences to keep in mind:

- Keyboard navigation flipped: **Up/Down walk the ranks, Left/Right move within a rank** (it was
  the reverse). The canvas comment and the docs say so.
- `layoutDependencyTree` is now **async**; `useDependencyTreeLayout` keeps the last finished layout
  on screen while a new one computes, so filtering does not blank the canvas.
- The unit suite asserts the owner-visible properties against the *drawn* path (sampled cubic):
  no card overlap at 200 nodes, no edge crossing a card, dependencies strictly downward, and
  identical output for shuffled input. The old algorithm's internals (barycenter passes, dummy
  vertices, waypoint snapping) are gone with it.
- Two measurement traps worth remembering: a node group's `getBBox()` includes the incident ring
  (measure the card rect, `data-testid="dt-node-card"`), and ELK paths start *on* the card border,
  so "is this point inside its own card" needs a nearest-card test rather than a containment test.
