# Dependency tree

> The **Dependency tree** page (`/orgs/{org}/dependency-tree`, under
> **Monitoring** in the sidebar) draws the organization's checks and the
> dependency edges between them, with each check's current health on its node.
> It answers the question a wall of red cannot: *what is the shape of this
> system, and where did the failure start?*

The page is read-only. It loads the graph from
`GET /api/v1/orgs/{org}/dependencies` and never writes to it. Dependencies are
created on the check itself — see
[Check dependencies](https://solidping.io/docs/features/check-dependencies.md).

## This page vs. a check's Dependencies card

| | Dependencies card | Dependency tree |
|---|---|---|
| Where | one check's page | org-wide page |
| Answers | what does *this* check depend on, and what depends on it? | what is the shape of the system, and which node is the root of the cascade? |
| Health | none: rows list the edge and its kind | status fill, glyph and incident ring on every node |
| Scope | one hop | every edge-linked check in the org, with depth collapse, focus and filters |
| Editing | add and remove parents | none — links to the check's edit page |

Both surfaces read the same edges. What hard and soft dependencies mean, how
cycles are prevented and how cascade rollup suppresses paging is documented
once in [Check dependencies](https://solidping.io/docs/features/check-dependencies.md#hard-and-soft-dependencies);
this page does not repeat it.

## Reading a node

Nodes are checks, laid out **top to bottom**: checks with no parent sit in the
top row, and everything that depends on them is drawn below. Colour is never
the only signal — every status also carries a glyph:

| Status | On the graph | Means |
|---|---|---|
| `up` | green fill, `✓` | the last result passed |
| `down` | red fill, `!` | the check is failing |
| `warning` | amber fill, `!` | the target is up but there is something to report; display-only and never notifies on its own |
| `degraded` | amber fill, `!` | aggregated status: a rolled-up window contained warnings but no dominating failure |
| `stale` | hollow, grey outline, `–` | no data: no result newer than the staleness threshold. Silence, not failure — see [No data](https://solidping.io/docs/features/incidents.md#no-data-stale-checks) |
| `created` | hollow, dashed grey outline, `…` | created, never executed |
| `validating` | hollow, dashed grey outline, `…` | a failure was seen, the confirmation period has not elapsed |
| `unknown` | hollow, grey outline, `?` | no status in the payload |

Two more node decorations:

- A **disabled** check (`enabled: false`) is drawn at reduced opacity.
- A node whose children are collapsed by the current depth (or by the focus
  mode's level limit) shows `+N hidden`: the number of its *direct* children
  that are not drawn. Click it (or press `+` on the node) to draw those
  children; **Collapse** hides them again.

### The two incident rings

An open incident is drawn as a ring around the node. The ring style is the
distinction the whole page exists for — it tells you which red node started the
cascade and which ones are only red because of it:

| Ring | Drawn when | Means |
|---|---|---|
| Thick solid red | the check has an active incident of its own | this node is the **root** of the cascade; its incident is the one paging |
| Thin dashed red | the check has an active incident that is rolled up under another node | this node is **down but paging is suppressed**: its incident exists and is attached to a parent's incident |

So a cluster of dashed rings around one solid ring reads as "one outage, many
symptoms", and the solid ring is where it started. A ring pulses while its
check is `down`, unless the operating system asks for reduced motion.

## Reading the edges

| Edge | Appearance | Meaning |
|---|---|---|
| Hard | solid line | a failure of the parent causes the failure of the dependent child; the child's incident rolls up instead of paging |
| Soft | dashed line | the checks are related, but neither causes the other; paging is unaffected |

Every edge runs from the **parent above to the dependent child below**: read it
as "the child depends on the parent". There is no arrowhead — the top-to-bottom
layering carries the direction. Edges are drawn as right-angle lines that route around
the cards, so a line never runs across a check box. The edges leaving one
parent share a single trunk that splits into a bus above its dependents, like
an org chart, so a check with dozens of dependents reads as one line rather
than dozens (the layout engine is ELK's layered algorithm, loaded only by this
page). Layout is deterministic: the same graph
renders in the same order every time.

Each node's second line shows its check type and check group UID
(`http · <group uid>`), or its slug when it has no type.

## The detail panel

Click a node (or press `Enter` on it) to open a detail panel: a right-side
sheet on desktop, a bottom sheet on phones. It is read-only — every action is a
link or a view change:

| In the panel | What it gives you |
|---|---|
| Check name | links to the check's page |
| Status badge, check type badge | the same vocabulary as the checks list |
| `Disabled` badge | only shown when the check is disabled |
| Incident line | "Open incident — root of the cascade" or "Incident rolled up under another node", matching the ring |
| Check type, Check group | the group is shown by UID and links to the group's edit page |
| Last status change | relative time of the last status transition |
| **Open check** | `/orgs/{org}/checks/{uid}` |
| **Edit dependencies** | the check's edit page, with the Dependencies section expanded (`?section=dependencies`) |
| **Open incidents** | the incidents list filtered to this check, including resolved ones |
| **Focus on this node** / **Clear focus** | toggles focus mode for this node |
| Close (`×`) or `Esc` | clears the selection |

## Moving around a large graph

| Control | Behaviour |
|---|---|
| Pan | drag the canvas background |
| Zoom | mouse wheel or trackpad over the canvas, or the zoom-in / zoom-out buttons. You can zoom out to 20 % of the fitted view, and in until a card is drawn at three times its natural size (at least 400 % of the fitted view), so any node is readable however wide the graph is |
| **Fit** | resets zoom and pan so the whole graph is visible. A filter, focus or depth change that produces a different layout refits it |
| Default depth | roots plus **3** levels of dependents; deeper children collapse into `+N hidden` |
| **Expand all** | renders every node (in focus mode: every ancestor and descendant of the focused node). It is disabled when nothing is hidden. When the filtered graph has more than **150** nodes it asks for confirmation; above **500** it is disabled and points you at the filters, search or focus instead |
| **Collapse** | returns to the depth-limited view, and hides the children revealed through `+N hidden` |
| Focus mode | keeps the focused node's ancestors and descendants, **2 levels each way**, and removes unrelated nodes from the canvas; a "Focused on …" line names the pinned node. On a graph too wide to read when fitted, focusing a node opens the view zoomed onto it; **Fit** shows the whole neighbourhood. To switch focus, hover a node (or tap it on a touch screen) and click the crosshair button on its top-right corner; on the focused node, which keeps its button visible, the same click clears focus |
| **Show disconnected checks** | adds checks that participate in no dependency as edge-less nodes (off by default; a separate fetch with `?includeIsolated=true`) |
| **Refresh** | refetches the graph immediately |

Two empty states are distinct: an org with no dependencies at all offers a link
to the checks list, and a filter combination that matches nothing offers
**Clear filters**.

If the stored data contains a dependency cycle (possible only if rows were
written outside the API, which refuses cycles), the page ignores one edge to
draw the graph and shows a warning banner asking you to report it.

Live updates: the page subscribes to check and incident events, so a check that
flips to `down` turns red, and incident rings appear and clear, without a
reload.

## Filters, and why the URL matters

Filters run in the browser over the fetched payload:

| Filter | Values |
|---|---|
| Status | multi-select over the eight statuses above |
| Type | one check type (`http`, `tcp`, …) |
| Group | one check group, by UID |
| Edge kind | all edges, hard only, or soft only |
| Search | case-insensitive substring of the check's name or slug |

An edge is only drawn when both of its endpoints survive the node filters, so a
status or search filter never leaves a line pointing at nothing.

All filter, selection and focus state lives in the URL. A view you have narrowed
down is therefore a link you can paste into an incident channel:

```text
/orgs/acme/dependency-tree?status=down,degraded&kind=hard&depth=2&q=api
```

| Search param | Meaning |
|---|---|
| `status` | comma-separated statuses, e.g. `down,degraded`; unknown values are dropped |
| `type` | one check type |
| `group` | one check group UID |
| `kind` | `hard` or `soft`; omitted means all edges |
| `q` | name/slug search text |
| `depth` | collapsed depth, clamped to 1–10; default 3 |
| `disconnected` | `1` includes edge-less checks |
| `focus` | UID of the node in focus mode |
| `sel` | UID of the node whose panel is open |

Pan and zoom are deliberately *not* in the URL: they describe your viewport,
not the content. `sel` and `focus` are, so a link can open the panel on the node
you are discussing. A `?sel=` whose node the current filters hide still opens
the panel; a `?focus=` whose node is filtered out is dropped, because a pin
with no pinned node would be a lie.

## Mobile

Below the `md` breakpoint (768 px) the SVG canvas is hidden and the same data is
rendered as a grouped, indented list:

- one row per check, nested under its parent, siblings sorted by name;
- a check with several parents appears under each of them — the topology is a
  DAG, not a tree, so a repeated row is honest, not a bug;
- a node whose parents were filtered out still gets a top-level row;
- each row is a status glyph plus the name, and the check type appears as an
  extra column from 640 px up; rows are at least 40 px tall;
- tapping a row opens the detail panel as a bottom sheet.

There is no pinch or pan on phones: at 375×667 the list is the faster answer.

## Keyboard and accessibility

| Key | Action |
|---|---|
| `Tab` / `Shift+Tab` | move through the nodes in layout order; while the panel is open, focus stays inside it |
| `↑` / `↓` | previous / next layer, keeping the horizontal slot |
| `←` / `→` | previous / next node within the same layer |
| `Enter` or `Space` | open the panel for the focused node; press again to close it |
| `F` | turn focus mode on or off for the focused node |
| `+` | show the children behind the focused node's `+N hidden` |
| `Esc` | close the panel; on the canvas, also clear focus mode |

The focus ring is always visible, and it is drawn separately from the status
stroke so the two never hide each other. The layered list described under
[Mobile](#mobile) is also the screen-reader fallback on desktop: it stays in the
accessibility tree, visually hidden, and every row announces its status as text,
so nothing on the page depends on colour.

With `prefers-reduced-motion: reduce`, the pan/zoom transition and the pulse on
down nodes are disabled. Pan, zoom and keyboard navigation still work.

## Getting a check onto the graph

Only checks that are wired to at least one dependency appear. A check with no
parents and no children is not on the graph — that is by design, not a bug:

1. Open the check and choose **Edit**.
2. Expand **Dependencies** and add the parent checks.
3. Come back here: the check and its edges are drawn.

Turn on **Show disconnected checks** to include every check in the org,
including those with no edges yet. That view is for finding checks you have not
wired up, not for editing: editing stays on the check page.

The full rules for adding dependencies — through the card, config-as-code or the
API — are in
[Check dependencies](https://solidping.io/docs/features/check-dependencies.md#depends-on-depended-on-by).

## Export to Mermaid

**Copy as Mermaid** copies the dependency graph as [Mermaid](https://mermaid.js.org/)
flowchart code. Paste it in a README, a wiki or a pull request (GitHub, GitLab and
Notion render it), or give it to an AI agent, which reads text far better than a
picture of the graph.

```mermaid
flowchart TD
  c_api["API"]
  c_cache["Cache"]
  c_db["Postgres"]
  c_web["Web"]
  c_api --> c_web
  c_cache -.-> c_api
  c_db --> c_api
```

- Each check sits below the checks it depends on, as on this page. Hard
  dependencies are solid arrows (`-->`), soft ones dotted (`-.->`).
- It is the whole organization's graph, not the filtered view. With **Show
  disconnected checks** on, the checks without dependencies are included.
- The status is left out, because pasted text is a snapshot and a "down" in it
  would be wrong the next day. Ask for it through the API or the CLI when you
  want it (`status=true`, `--status`): down, degraded, open-incident and disabled
  checks then get a Mermaid class.

The same text comes from the API and the CLI:

```bash
curl -H "Authorization: Bearer $TOKEN" \
  "https://solidping.acme.com/api/v1/orgs/acme/dependencies?format=mermaid"

sp checks deps graph --format mermaid            # add --status, --include-isolated
```

## Not in this version

- **No editing in the graph.** Dependencies are added and removed on the check's
  edit page, not by dragging or clicking edges here.
- **Checks only.** There are no business-service or check-group aggregate
  nodes, no label-based sections, and no region grouping.
- **No image export or minimap.** The graph exports as Mermaid text (above), not
  as PNG/SVG/Graphviz, and there is no minimap; use focus, filters and browser
  zoom instead.
- **Not embedded in incidents.** It is an org-level page, not a tab on an
  incident.
- **No on-call attribution.** The panel does not say who is on call for a node;
  it points at the check's incidents instead.
