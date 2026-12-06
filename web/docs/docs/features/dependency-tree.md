---
sidebar_position: 29
title: Dependency tree
---

# Dependency tree

During an outage the checks list shows a wall of red, one row per check. The
question an operator actually asks is different: **what is the shape of this
system, and where did the cascade start?** The dependency tree answers that.
It is a read-only, org-wide view of how checks depend on each other, with the
current health drawn straight onto the graph — green nodes are up, red nodes
are down, and the node that is the root of an open incident is ringed so you
can find it without tracing edges by hand.

The underlying relationships are created on each check (see
[Check Dependencies](./check-dependencies)); this page only reads and displays
them, so nothing here can be edited.

## Reading the graph

Nodes are checks, laid out left to right: roots (checks with no parent) at the
left, their dependents further right. A node's fill and glyph always say the
same thing together, so colour is never the only signal:

- **Green with a ✓** — up.
- **Red with a `!`** — down.
- **Amber with a `!`** — warning or degraded.
- **Hollow grey with a `–`** — stale: the check stopped reporting (silence,
  not failure).
- **Dashed outline with `…`** — created or validating: new, not yet reporting.
- **Hollow grey with `?`** — unknown status.

Open incidents add a ring around the node:

- **Thick solid red ring** — this check has an active incident of its own: it
  is the root of the cascade.
- **Thin dashed red ring** — down, but its incident is rolled up / paging is
  suppressed under another node. If you see a cluster of dashed rings and one
  solid ring, the solid one is where the incident started.

Edges are drawn from parent to child. A **solid** edge is a **hard**
dependency (the parent's failure suppresses paging on the child); a **dashed**
edge is a **soft** dependency (informational, paging still fires).

## Working with the graph

- **Pan and zoom**: drag the canvas, scroll the mouse wheel, or use the
  `+` / `−` / `Fit` buttons. `Fit` brings the whole graph back into view.
- **Keyboard**: every node is focusable. Arrow keys move between nodes
  (left/right across layers, up/down within a layer), `Enter` selects, `F`
  focuses a node, `Esc` clears. The focus ring is always visible.
- **Default depth**: the graph shows roots plus three levels of dependents;
  deeper nodes collapse into a "+N hidden" marker. `Expand all` renders
  everything (it asks for confirmation on large graphs).
- **Focus a node**: focusing re-renders the graph to that node's closest
  ancestors and descendants — useful in a large org when you only care about
  one cascade. `Clear focus` restores the whole graph.
- **Show disconnected checks**: off by default; on, checks that participate in
  no dependency are included as edge-less nodes.
- **Filters**: status, check type, check group, edge kind (hard/soft) and a
  name/slug search. Filters are client-side and live in the URL, so a filtered
  view can be shared as a link.
- **Live updates**: the page refreshes the graph on live check status and
  incident events — a node turns red without a reload.

## Mobile

Below tablet width the SVG canvas is replaced by a grouped, indented list of
the same nodes (status glyph, name, type, group), one row per check — at
375×667 the list is the faster answer, and there is nothing to pinch or pan.
The list doubles as the screen-reader fallback on desktop.

## Where to edit dependencies

This page is read-only by design. To add or change a dependency, open the
check and edit it there — see [Check Dependencies](./check-dependencies).
