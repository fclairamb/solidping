// Pure layered (Sugiyama-style) layout for the dependency tree page.
// Spec: specs/todos/2026-12-06-01-dependency-tree.md §"Layout engine" and
// §"Scale and interaction model".
//
// Why hand-rolled: the topology is a guaranteed DAG (assertNoCycle on every
// edge create) and the CSP forbids eval/new Function, so a graph library
// would be unaudited browser-run layout code. A layered layout is small,
// deterministic and pure — no React, no DOM, no randomness, no clock.

export interface LayoutInputNode {
  uid: string;
  name: string;
  slug?: string;
}

export interface LayoutInputEdge {
  uid: string;
  parentCheckUid: string;
  childCheckUid: string;
  kind: string;
}

export interface LayoutBox {
  uid: string;
  x: number;
  y: number;
  width: number;
  height: number;
  layer: number;
}

export interface LayoutEdgePath {
  uid: string;
  parentCheckUid: string;
  childCheckUid: string;
  kind: string;
  d: string;
}

export interface LayoutResult {
  cycleDetected: boolean;
  /** Deterministic: same input always yields the same output. */
  nodes: LayoutBox[];
  edges: LayoutEdgePath[];
  /** Ordered uids per layer — the canvas uses this for keyboard/tab order. */
  layers: string[][];
  width: number;
  height: number;
  componentCount: number;
  bounds: { minX: number; minY: number; maxX: number; maxY: number };
}

export interface LayoutOptions {
  layerGap?: number;
  nodeGap?: number;
  nodeWidth?: number;
  nodeHeight?: number;
  padding?: number;
  barycenterPasses?: number;
  /** Extra vertical separation between consecutive components in a layer column. */
  componentGap?: number;
}

interface ResolvedOptions {
  layerGap: number;
  nodeGap: number;
  nodeWidth: number;
  nodeHeight: number;
  padding: number;
  barycenterPasses: number;
  componentGap: number;
  /**
   * Vertical room a dummy vertex takes in its layer, in px. Dummies only need
   * a free band for a horizontal run, so they cost a fraction of a node row:
   * with the node pitch a long edge inflated the column by 88px per hop, which
   * pushed real nodes down and doubled the canvas height (visible on a graph
   * with two multi-layer edges).
   */
  dummyGap: number;
}

const DEFAULTS: ResolvedOptions = {
  layerGap: 220,
  nodeGap: 32,
  nodeWidth: 180,
  nodeHeight: 56,
  padding: 24,
  barycenterPasses: 4,
  componentGap: 64,
  dummyGap: 24,
};

// Roots = nodes with no incoming parent edge. Orphan edges (endpoint missing
// from `nodes`) are ignored — the API can hand us a stale edge after a check
// was deleted, and layout must never crash on it.
export function rootsOf(
  nodes: LayoutInputNode[],
  edges: LayoutInputEdge[],
): string[] {
  const uids = new Set(nodes.map((n) => n.uid));
  const hasParent = new Set<string>();
  for (const e of edges) {
    if (!uids.has(e.parentCheckUid) || !uids.has(e.childCheckUid)) continue;
    hasParent.add(e.childCheckUid);
  }
  return nodes.filter((n) => !hasParent.has(n.uid)).map((n) => n.uid);
}

function byNameThenUid(a: LayoutInputNode, b: LayoutInputNode): number {
  if (a.name !== b.name) return a.name < b.name ? -1 : 1;
  if (a.uid !== b.uid) return a.uid < b.uid ? -1 : 1;
  return 0;
}

/**
 * Restrict the graph to nodes within `depth` levels of the roots (level 0 =
 * roots), plus the edges between kept nodes. `hiddenByNode` maps a kept node
 * uid to how many of its *direct* children were dropped (only entries with a
 * positive count are included) so the UI can render "+N hidden".
 */
export function collapseToDepth(
  nodes: LayoutInputNode[],
  edges: LayoutInputEdge[],
  depth: number,
): {
  nodes: LayoutInputNode[];
  edges: LayoutInputEdge[];
  hiddenByNode: Map<string, number>;
} {
  const nodeByUid = new Map(nodes.map((n) => [n.uid, n]));
  // Orphan edges are dropped up front: an endpoint that is not a real node
  // can neither be kept nor hidden.
  const internal = edges.filter(
    (e) => nodeByUid.has(e.parentCheckUid) && nodeByUid.has(e.childCheckUid),
  );

  const childrenOf = new Map<string, string[]>();
  const roots = rootsOf(nodes, internal);
  const kept = new Set<string>(roots);
  let frontier = roots;
  for (let level = 0; level < depth; level++) {
    const next: string[] = [];
    for (const uid of frontier) {
      for (const child of childrenFor(childrenOf, internal, uid)) {
        if (!kept.has(child)) {
          kept.add(child);
          next.push(child);
        }
      }
    }
    frontier = next;
  }

  const hiddenByNode = new Map<string, number>();
  const keptNodes: LayoutInputNode[] = [];
  for (const n of nodes) {
    if (!kept.has(n.uid)) continue;
    keptNodes.push(n);
    let hidden = 0;
    for (const child of childrenFor(childrenOf, internal, n.uid)) {
      if (!kept.has(child)) hidden++;
    }
    if (hidden > 0) hiddenByNode.set(n.uid, hidden);
  }
  return {
    nodes: keptNodes,
    edges: internal.filter(
      (e) => kept.has(e.parentCheckUid) && kept.has(e.childCheckUid),
    ),
    hiddenByNode,
  };
}

// childrenFor collects (and memoises) the distinct children of `uid` among
// internal edges. Deduplication matters because duplicate parent→child rows
// would otherwise double-count hidden children and skew barycenters.
function childrenFor(
  memo: Map<string, string[]>,
  edges: LayoutInputEdge[],
  uid: string,
): string[] {
  const cached = memo.get(uid);
  if (cached) return cached;
  const seen = new Set<string>();
  const children: string[] = [];
  for (const e of edges) {
    if (e.parentCheckUid !== uid || seen.has(e.childCheckUid)) continue;
    seen.add(e.childCheckUid);
    children.push(e.childCheckUid);
  }
  memo.set(uid, children);
  return children;
}

export function layoutDependencyTree(
  nodes: LayoutInputNode[],
  edges: LayoutInputEdge[],
  opts?: LayoutOptions,
): LayoutResult {
  const o: ResolvedOptions = { ...DEFAULTS, ...opts };
  if (nodes.length === 0) {
    return {
      cycleDetected: false,
      nodes: [],
      edges: [],
      layers: [],
      width: 0,
      height: 0,
      componentCount: 0,
      bounds: { minX: 0, minY: 0, maxX: 0, maxY: 0 },
    };
  }

  const nodeByUid = new Map(nodes.map((n) => [n.uid, n]));
  // Orphan edges never enter the layout — see rootsOf for the rationale.
  let keptEdges = edges.filter(
    (e) => nodeByUid.has(e.parentCheckUid) && nodeByUid.has(e.childCheckUid),
  );

  // 1. Cycle safety net (spec step 1). Kahn's algorithm; if nodes survive,
  // the input contains a cycle (a row predating assertNoCycle, or hand-written
  // SQL). Drop the lexicographically lowest edge uid among edges whose both
  // endpoints are still cyclic, and re-run. Each iteration removes exactly one
  // edge, so the loop always terminates; in a real DAG it never runs.
  let cycleDetected = false;
  for (;;) {
    const indegree = new Map<string, number>();
    for (const uid of nodeByUid.keys()) indegree.set(uid, 0);
    for (const e of keptEdges) {
      indegree.set(e.childCheckUid, (indegree.get(e.childCheckUid) ?? 0) + 1);
    }
    const queue: string[] = [];
    for (const [uid, deg] of indegree) {
      if (deg === 0) queue.push(uid);
    }
    let processed = 0;
    for (let head = 0; head < queue.length; head++) {
      processed++;
      for (const e of keptEdges) {
        if (e.parentCheckUid !== queue[head]) continue;
        const next = (indegree.get(e.childCheckUid) ?? 0) - 1;
        indegree.set(e.childCheckUid, next);
        if (next === 0) queue.push(e.childCheckUid);
      }
    }
    if (processed === nodeByUid.size) break;
    cycleDetected = true;
    const cyclic = new Set<string>();
    for (const [uid, deg] of indegree) {
      if (deg > 0) cyclic.add(uid);
    }
    let victim: LayoutInputEdge | undefined;
    for (const e of keptEdges) {
      if (!cyclic.has(e.parentCheckUid) || !cyclic.has(e.childCheckUid)) continue;
      if (!victim || e.uid < victim.uid) victim = e;
    }
    // `victim` always exists when processed < nodeCount: a cyclic remainder
    // must contain at least one edge between cyclic nodes.
    if (!victim) break;
    keptEdges = keptEdges.filter((e) => e !== victim);
  }

  // 2. Layering: longest path from roots, in one topological pass (spec
  // step 2). Every disconnected component's root lands at layer 0.
  const layerByUid = new Map<string, number>();
  const topoOrder: string[] = [];
  {
    const indegree = new Map<string, number>();
    for (const uid of nodeByUid.keys()) indegree.set(uid, 0);
    for (const e of keptEdges) {
      indegree.set(e.childCheckUid, (indegree.get(e.childCheckUid) ?? 0) + 1);
    }
    const queue: string[] = [];
    for (const [uid, deg] of indegree) {
      if (deg === 0) queue.push(uid);
      layerByUid.set(uid, 0);
    }
    for (let head = 0; head < queue.length; head++) {
      const cur = queue[head];
      topoOrder.push(cur);
      for (const e of keptEdges) {
        if (e.parentCheckUid !== cur) continue;
        const candidate = (layerByUid.get(cur) ?? 0) + 1;
        if (candidate > (layerByUid.get(e.childCheckUid) ?? 0)) {
          layerByUid.set(e.childCheckUid, candidate);
        }
        const next = (indegree.get(e.childCheckUid) ?? 0) - 1;
        indegree.set(e.childCheckUid, next);
        if (next === 0) queue.push(e.childCheckUid);
      }
    }
  }

  // Connected components over the undirected edge set, used for block packing
  // (spec step 4). Component identity must not depend on input order, so each
  // component is keyed by the lexicographically smallest member uid and
  // components are indexed by that key.
  const compIndex = new Map<string, number>();
  let componentCount: number;
  {
    const visited = new Set<string>();
    const components: string[][] = [];
    for (const uid of nodeByUid.keys()) {
      if (visited.has(uid)) continue;
      const members: string[] = [];
      const stack = [uid];
      visited.add(uid);
      while (stack.length) {
        const cur = stack.pop() ?? "";
        members.push(cur);
        for (const e of keptEdges) {
          const next =
            e.parentCheckUid === cur
              ? e.childCheckUid
              : e.childCheckUid === cur
                ? e.parentCheckUid
                : undefined;
          if (next === undefined || visited.has(next)) continue;
          visited.add(next);
          stack.push(next);
        }
      }
      components.push(members);
    }
    components.sort((a, b) => {
      const ka = a.reduce((m, u) => (u < m ? u : m), a[0] ?? "");
      const kb = b.reduce((m, u) => (u < m ? u : m), b[0] ?? "");
      return ka < kb ? -1 : ka > kb ? 1 : 0;
    });
    components.forEach((members, i) => {
      for (const uid of members) compIndex.set(uid, i);
    });
    componentCount = components.length;
  }

  // 2b. Dummy vertices (Sugiyama step the original layout skipped). An edge
  // spanning more than one layer gets one 0×0 dummy occupant per intermediate
  // layer, so long edges participate in crossing minimisation and can be
  // routed around node boxes instead of straight through them (the defect
  // this fixes: db→web was drawn through api's box). Dummy uids embed the
  // edge uid and layer so they are deterministic and can never collide with
  // a real node uid.
  const DUMMY_PREFIX = "\u0000d:";
  const isDummy = (uid: string): boolean => uid.startsWith(DUMMY_PREFIX);
  const dummyUid = (edgeUid: string, layer: number): string =>
    `${DUMMY_PREFIX}${edgeUid}#${layer}`;
  // Inverse of dummyUid: the layer is everything after the final '#'.
  const layerOfDummy = (uid: string): number =>
    Number(uid.slice(uid.lastIndexOf("#") + 1));
  // Intermediate occupants per long edge, ordered parent.layer+1 …
  // child.layer-1. Only surviving (acyclic, non-orphan) edges get dummies.
  const dummyUidsByEdge = new Map<string, string[]>();
  for (const e of keptEdges) {
    const pl = layerByUid.get(e.parentCheckUid) ?? 0;
    const cl = layerByUid.get(e.childCheckUid) ?? 0;
    if (cl - pl <= 1) continue;
    const chain: string[] = [];
    for (let l = pl + 1; l < cl; l++) {
      const du = dummyUid(e.uid, l);
      chain.push(du);
      // A dummy belongs to its edge's component so block packing keeps the
      // whole chain inside one consecutive block.
      compIndex.set(du, compIndex.get(e.parentCheckUid) ?? 0);
    }
    dummyUidsByEdge.set(e.uid, chain);
  }

  // 3. Within-layer ordering (spec step 3). Initial order by name then uid,
  // grouped by component so a component's nodes stay a consecutive block.
  // `fullLayers` holds the expanded graph (real nodes + dummies); the
  // exported `layers` is filtered back to real uids because the canvas uses
  // it for keyboard/tab order and must never see a dummy.
  const maxLayer = Math.max(...Array.from(layerByUid.values(), (v) => v));
  const fullLayers: string[][] = Array.from({ length: maxLayer + 1 }, () => []);
  {
    const initial = [...nodes].sort((a, b) => {
      const ca = compIndex.get(a.uid) ?? 0;
      const cb = compIndex.get(b.uid) ?? 0;
      if (ca !== cb) return ca - cb;
      return byNameThenUid(a, b);
    });
    for (const n of initial) {
      fullLayers[layerByUid.get(n.uid) ?? 0].push(n.uid);
    }
    // Dummies start after the real nodes of their layer, sorted by uid so the
    // starting order does not depend on edge input order; the barycenter
    // sweeps below take it from there.
    const dummiesByLayer = new Map<number, string[]>();
    for (const [ , chain] of dummyUidsByEdge) {
      for (const du of chain) {
        const l = layerOfDummy(du);
        const list = dummiesByLayer.get(l);
        if (list) list.push(du);
        else dummiesByLayer.set(l, [du]);
      }
    }
    for (const [l, list] of dummiesByLayer) {
      fullLayers[l].push(...list.sort((a, b) => (a < b ? -1 : a > b ? 1 : 0)));
    }
  }
  const positionOf = new Map<string, number>();  for (let li = 0; li < fullLayers.length; li++) {
    fullLayers[li].forEach((uid, i) => positionOf.set(uid, i));
  }

  // Adjacency over the expanded graph: a dummy's neighbours are the previous
  // and next occupants of its own edge's chain, so a long edge pulls on the
  // ordering one hop at a time exactly like an adjacent edge would.
  const parentsOf = new Map<string, string[]>();
  const childrenOf = new Map<string, string[]>();
  for (const e of keptEdges) {
    const path = [
      e.parentCheckUid,
      ...(dummyUidsByEdge.get(e.uid) ?? []),
      e.childCheckUid,
    ];
    for (let i = 0; i + 1 < path.length; i++) {
      pushDistinct(parentsOf, path[i + 1], path[i]);
      pushDistinct(childrenOf, path[i], path[i + 1]);
    }
  }

  // Barycenter sweeps: alternate top-down (order by mean parent position) and
  // bottom-up (mean child position). Nodes with no neighbours on the relevant
  // side keep their current slot — sorting them by their existing index keeps
  // the sort stable and deterministic. The component key stays the primary
  // sort term so blocks never interleave (spec step 4).
  for (let pass = 0; pass < o.barycenterPasses; pass++) {
    const topDown = pass % 2 === 0;
    for (let step = 0; step < fullLayers.length; step++) {
      const li = topDown ? step : fullLayers.length - 1 - step;
      if (li === 0 && topDown) continue;
      const neighbourPos = topDown ? parentsOf : childrenOf;
      const adjacent = topDown ? li - 1 : li + 1;
      if (adjacent < 0 || adjacent >= fullLayers.length) continue;
      fullLayers[li] = fullLayers[li]
        .map((uid, i) => ({ uid, i }))
        .sort((a, b) => {
          const ca = compIndex.get(a.uid) ?? 0;
          const cb = compIndex.get(b.uid) ?? 0;
          if (ca !== cb) return ca - cb;
          return (
            barycenter(a.uid, neighbourPos, positionOf, a.i) -
            barycenter(b.uid, neighbourPos, positionOf, b.i)
          );
        })
        .map((entry) => entry.uid);
    }
    for (let li = 0; li < fullLayers.length; li++) {
      fullLayers[li].forEach((uid, i) => positionOf.set(uid, i));
    }
  }

  // 4. Geometry. x comes from the layer column; y comes from the slot within
  // the layer, plus an accumulated componentGap whenever the scan crosses
  // into the next component's block. Because blocks are consecutive per
  // layer, an edge can never visually suggest it crosses between components.
  const boxes = new Map<string, LayoutBox>();
  let maxBottom = 0;
  const colX = (li: number): number =>
    o.padding + li * (o.nodeWidth + o.layerGap);
  for (let li = 0; li < fullLayers.length; li++) {
    let extra = 0;
    let prevComp: number | undefined;
    // Cursor instead of `index * pitch`: a dummy takes `dummyGap`, a node
    // takes `nodeHeight + nodeGap`, so a slot's meaning stays "this much
    // vertical room" and the layer stays compact.
    let cursor = o.padding;
    fullLayers[li].forEach((uid) => {
      const comp = compIndex.get(uid) ?? 0;
      if (prevComp !== undefined && comp !== prevComp) extra += o.componentGap;
      prevComp = comp;
      const dummy = isDummy(uid);
      const y = cursor + extra;
      // A dummy is a 0-height point placed at the centre of its band, so a
      // horizontal run there is clear of the neighbouring node rows.
      const centre = dummy ? y + o.dummyGap / 2 : y + o.nodeHeight / 2;
      const bottom = dummy ? y + o.dummyGap : y + o.nodeHeight;
      if (bottom > maxBottom) maxBottom = bottom;
      boxes.set(
        uid,
        dummy
          ? { uid, x: colX(li), y: centre, width: 0, height: 0, layer: li }
          : { uid, x: colX(li), y, width: o.nodeWidth, height: o.nodeHeight, layer: li },
      );
      cursor += dummy ? o.dummyGap : o.nodeHeight + o.nodeGap;
    });
  }

  // 5. Edges: orthogonal staircase parent-right → child-left. Every vertical
  // move happens at the centre of the gap between two layer columns, so a
  // riser can never cross a node box; horizontal runs happen at the target
  // occupant's y, which for a dummy is the empty band of its slot. The
  // single-hop shape (M x1 y1 H midX V y2 H x2 with midX at the gap centre)
  // is byte-identical to the pre-dummy router, so adjacent-layer edges and
  // the canvas are unaffected. Same-layer edges cannot occur in a
  // longest-path DAG layering (layer(child) ≥ layer(parent)+1), so any that
  // slipped through are skipped. Kind is passed through untouched — colour
  // and dash styling belong to the canvas, not to geometry.
  const edgePaths: LayoutEdgePath[] = [];
  for (const e of keptEdges) {
    const p = boxes.get(e.parentCheckUid);
    const c = boxes.get(e.childCheckUid);
    if (!p || !c || p.layer === c.layer) continue;
    const chain = dummyUidsByEdge.get(e.uid) ?? [];
    const y1 = p.y + p.height / 2;
    const parts: string[] = [`M ${p.x + p.width} ${y1}`];
    let y = y1;
    let prevLayer = p.layer;
    for (let i = 0; i <= chain.length; i++) {
      const last = i === chain.length;
      const t = (last ? c : boxes.get(chain[i])) as LayoutBox;
      parts.push(`H ${colX(prevLayer) + o.nodeWidth + o.layerGap / 2}`);
      const ty = t.y + t.height / 2;
      if (ty !== y) parts.push(`V ${ty}`);
      y = ty;
      // The H into a dummy's own x is omitted: the dummy x and the next
      // gap centre are collinear at the dummy's y, so merging them keeps
      // the path identical geometrically with one fewer command.
      if (last) parts.push(`H ${t.x}`);
      prevLayer = t.layer;
    }
    edgePaths.push({
      uid: e.uid,
      parentCheckUid: e.parentCheckUid,
      childCheckUid: e.childCheckUid,
      kind: e.kind,
      d: parts.join(" "),
    });
  }

  // Real-uid projection of the final (post-sweep) ordering — the canvas uses
  // this for keyboard/tab order and must never see a dummy.
  const layers = fullLayers.map((layer) => layer.filter((uid) => !isDummy(uid)));
  const orderedNodes: LayoutBox[] = [];
  for (const layer of layers) {
    for (const uid of layer) {
      const box = boxes.get(uid);
      if (box) orderedNodes.push(box);
    }
  }

  // Edge output is sorted by uid so the whole result is byte-for-byte
  // deterministic regardless of input edge order.
  edgePaths.sort((a, b) => (a.uid < b.uid ? -1 : a.uid > b.uid ? 1 : 0));

  // 6. Degenerate cases fall out of the general code: no edges → every node
  // at layer 0 stacked vertically; a single node → one box at padding.
  const width = o.padding + maxLayer * (o.nodeWidth + o.layerGap) + o.nodeWidth + o.padding;
  const height = maxBottom + o.padding;
  return {
    cycleDetected,
    nodes: orderedNodes,
    edges: edgePaths,
    layers,
    width,
    height,
    componentCount,
    bounds: {
      minX: o.padding,
      minY: o.padding,
      maxX: o.padding + maxLayer * (o.nodeWidth + o.layerGap) + o.nodeWidth,
      // maxBottom includes dummy centres (0-extent points), so the bounds
      // always cover every occupant, dummy or not.
      maxY: maxBottom,
    },
  };
}

function pushDistinct(
  map: Map<string, string[]>,
  key: string,
  value: string,
): void {
  const list = map.get(key);
  if (!list) {
    map.set(key, [value]);
    return;
  }
  if (!list.includes(value)) list.push(value);
}

// barycenter returns the mean position of a node's neighbours on one side;
// a node with no neighbours keeps its current slot index so the stable sort
// leaves it where it was.
function barycenter(
  uid: string,
  neighbours: Map<string, string[]>,
  positionOf: Map<string, number>,
  fallback: number,
): number {
  const list = neighbours.get(uid) ?? [];
  if (list.length === 0) return fallback;
  let sum = 0;
  for (const n of list) sum += positionOf.get(n) ?? 0;
  return sum / list.length;
}
