import type { ElkExtendedEdge, ElkNode, ElkPort } from "elkjs/lib/elk-api";

// The dependency tree's geometry comes from ELK (Eclipse Layout Kernel, the
// layered algorithm Mermaid bundles as its default engine). It is the part we
// should not hand-roll: rank assignment, crossing minimisation and edge
// routing with node avoidance are a solved problem, and a bespoke
// 500-line approximation kept producing lines through cards and long shared
// rails (see spec 2026-12-06-01, "Layout engine"). Edges are drawn as
// right-angle polylines along ELK's orthogonal route — measured on both the
// demo and an 11-node fixture, that route has the same crossing/clearance
// numbers as splines, so the choice is purely visual. What stays ours is
// everything ELK has no opinion about: which node is what, status colours,
// the two incident rings, keyboard order, and the layout *contract* the page
// and canvas consume.
//
// ELK runs asynchronously, so this module exports an async function and the
// page awaits it through useDependencyTreeLayout. `elk.bundled.js` is imported
// dynamically so Vite emits it as a separate chunk: the dashboard, login and
// checks list never download it.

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
  /** Rank index, 0 = topmost. Used for keyboard navigation and the fallback table. */
  layer: number;
}

export interface LayoutEdgePath {
  uid: string;
  parentCheckUid: string;
  childCheckUid: string;
  kind: string;
  /** SVG path: ELK's orthogonal route, with a small hop where it crosses another edge. */
  d: string;
}

export interface LayoutResult {
  /** True when the input contained a cycle; one back-edge was dropped to lay it out. */
  cycleDetected: boolean;
  nodes: LayoutBox[];
  edges: LayoutEdgePath[];
  /** Node uids per rank, ordered left→right. Dependencies point downward, so this is top→bottom. */
  layers: string[][];
  width: number;
  height: number;
  componentCount: number;
  /** Points where two edges cross, each drawn as a hop on the horizontal line. */
  crossingCount: number;
  bounds: { minX: number; minY: number; maxX: number; maxY: number };
}

export interface LayoutOptions {
  /** Card size. Wide cards read a check name without truncation. */
  nodeWidth?: number;
  nodeHeight?: number;
  /** Vertical distance between one rank's cards and the next rank's. */
  rankGap?: number;
  /** Horizontal distance between cards in the same rank. */
  nodeGap?: number;
  /** Distance between edge routes, and between an edge and a card it passes. */
  edgeGap?: number;
  /**
   * Vertical room between a card's border and an edge's horizontal run in the
   * band below it. ELK's default is 10px, which puts a turn almost flush with
   * the card and reads as a border rather than as a separate line. 44px leaves
   * ~34px of *visible* clearance once the open-incident ring (7px + 3px stroke)
   * is drawn around the card.
   */
  edgeTurnGap?: number;
  padding?: number;
}

export const DEFAULT_LAYOUT_OPTIONS: Required<LayoutOptions> = {
  nodeWidth: 180,
  nodeHeight: 56,
  rankGap: 80,
  nodeGap: 45,
  edgeGap: 16,
  edgeTurnGap: 44,
  padding: 24,
};

type ElkConstructor = new () => {
  layout: (graph: ElkNode) => Promise<ElkNode>;
};

// One import per session, shared by every call. Keeping the promise (not the
// module) means two pages rendering at once share a single fetch.
let elkPromise: Promise<ElkConstructor> | null = null;

function loadElk(): Promise<ElkConstructor> {
  if (!elkPromise) {
    elkPromise = import("elkjs/lib/elk.bundled.js").then(
      (mod) => (mod.default ?? mod) as unknown as ElkConstructor,
    );
  }
  return elkPromise;
}

/** Ranks come from ELK's y coordinates: every node in a rank shares its y. */
const RANK_TOLERANCE = 2;

export async function layoutDependencyTree(
  nodes: LayoutInputNode[],
  edges: LayoutInputEdge[],
  opts: LayoutOptions = {},
): Promise<LayoutResult> {
  const o = { ...DEFAULT_LAYOUT_OPTIONS, ...opts };
  const nodeByUid = new Map(nodes.map((n) => [n.uid, n]));

  // Drop edges whose endpoints are not both present (a dependency row can
  // outlive a deleted check) and break cycles deterministically before ELK
  // sees the graph: ELK would break them itself, but silently and in its own
  // order, and the UI needs to know a cycle exists to warn about it.
  // ELK's crossing minimisation starts from the input order, so the same
  // graph must always reach it in the same order: by name (a readable
  // left-to-right tie-break), then uid.
  const sortedNodes = [...nodes].sort(
    (a, b) => compareStrings(a.name, b.name) || compareStrings(a.uid, b.uid),
  );
  const present = edges
    .filter((e) => nodeByUid.has(e.parentCheckUid) && nodeByUid.has(e.childCheckUid))
    .sort((a, b) => compareStrings(a.uid, b.uid));
  const { kept, cycleDetected } = breakCycles(present);

  if (nodes.length === 0) {
    return {
      cycleDetected,
      nodes: [],
      edges: [],
      layers: [],
      width: 0,
      height: 0,
      componentCount: 0,
      crossingCount: 0,
      bounds: { minX: 0, minY: 0, maxX: 0, maxY: 0 },
    };
  }

  const Elk = await loadElk();
  const elk = new Elk();

  // Transitive closure is off: our edges are plain arrows, and the layered
  // algorithm only needs the direct relations. ORTHOGONAL is the reason this
  // change exists: ELK gives every edge its own lane inside the gaps, so a
  // bundle no longer collapses onto one shared riser, and it keeps the route
  // clear of the cards. Straight segments, no curve smoothing.
  const graphWith = (strategy: Record<string, string>): ElkNode => ({
    id: "root",
    layoutOptions: {
      ...strategy,
      "elk.algorithm": "layered",
      "elk.direction": "DOWN",
      "elk.edgeRouting": "ORTHOGONAL",
      "elk.layered.nodePlacement.strategy": "NETWORK_SIMPLEX",
      // A node with many dependents (a message broker, a database) would
      // otherwise get one lane per edge: fifty parallel horizontal lines that
      // read as a wall. Merged, the edges leave the parent as one trunk and
      // split into a bus above the children, like an org chart. The trunks
      // are per kind, through the ports below: one shared trunk for hard and
      // soft edges drew the solid line over the dashed one, so nobody could
      // tell which dependency was which (issue #1371).
      "elk.layered.mergeEdges": "true",
      "elk.spacing.nodeNode": String(o.nodeGap),
      "elk.layered.spacing.nodeNodeBetweenLayers": String(o.rankGap),
      "elk.spacing.edgeNode": String(o.edgeGap),
      // Where a route turns after leaving a card. ELK's 10px default hugs the
      // card; 32px makes the horizontal run read as its own line.
      "elk.layered.spacing.edgeNodeBetweenLayers": String(o.edgeTurnGap),
      "elk.spacing.edgeEdge": String(Math.round(o.edgeGap * 0.75)),
      "elk.padding": `[top=${o.padding},left=${o.padding},bottom=${o.padding},right=${o.padding}]`,
    },
    children: sortedNodes.map((n) => ({
      id: n.uid,
      width: o.nodeWidth,
      height: o.nodeHeight,
      layoutOptions: { "elk.portConstraints": "FIXED_SIDE" },
      ports: portsOf(n.uid, kept),
    })),
    edges: kept.map((e) => ({
      id: e.uid,
      sources: [portId(e.parentCheckUid, "out", e.kind)],
      targets: [portId(e.childCheckUid, "in", e.kind)],
    })),
  });

  // ELK minimises crossings with a heuristic, and no single setting wins on
  // every graph: the thorough sweep removes crossings on most graphs but adds
  // one on others. So we lay out with each strategy and keep the picture with
  // the fewest crossings actually drawn (counted on the routed lines, merged
  // trunks included), the first one on a tie. The candidates are fixed, so the
  // result stays deterministic. Large graphs, where a layout already takes a
  // while, only get the first one.
  const strategies =
    nodes.length > MAX_NODES_FOR_STRATEGY_SEARCH
      ? CROSSING_STRATEGIES.slice(0, 1)
      : CROSSING_STRATEGIES;
  let laidOut: ElkNode | null = null;
  let fewest = Number.POSITIVE_INFINITY;
  for (const strategy of strategies) {
    const candidate = await elk.layout(graphWith(strategy));
    const crossings = findCrossings(routesOf(candidate, kept)).crossingCount;
    if (crossings < fewest) {
      laidOut = candidate;
      fewest = crossings;
    }
    if (fewest === 0) break;
  }
  if (!laidOut) throw new Error("dependency tree layout produced no candidate");
  const childById = new Map((laidOut.children ?? []).map((c) => [c.id, c]));

  const boxes: LayoutBox[] = nodes.map((n) => {
    const child = childById.get(n.uid);
    return {
      uid: n.uid,
      x: child?.x ?? o.padding,
      y: child?.y ?? o.padding,
      width: child?.width ?? o.nodeWidth,
      height: child?.height ?? o.nodeHeight,
      layer: 0,
    };
  });

  // A rank is a group of boxes sharing a y, which is how ELK's DOWN direction
  // lays them out. Grouping by value (not by trusting an index) keeps this
  // correct when ELK skips a rank for a sparse level.
  const rankYs: number[] = [];
  for (const box of [...boxes].sort((a, b) => a.y - b.y)) {
    const last = rankYs[rankYs.length - 1];
    if (last === undefined || Math.abs(box.y - last) > RANK_TOLERANCE) {
      rankYs.push(box.y);
    }
  }
  const rankOf = (y: number): number => {
    let best = 0;
    let bestDistance = Number.POSITIVE_INFINITY;
    rankYs.forEach((rankY, index) => {
      const distance = Math.abs(rankY - y);
      if (distance < bestDistance) {
        bestDistance = distance;
        best = index;
      }
    });
    return best;
  };
  for (const box of boxes) box.layer = rankOf(box.y);

  const layers: string[][] = rankYs.map(() => []);
  const boxByUid = new Map(boxes.map((box) => [box.uid, box]));
  for (const box of boxes) layers[box.layer].push(box.uid);
  for (const layer of layers) {
    // Within a rank, tab order follows the visual left→right order.
    layer.sort((a, b) => (boxByUid.get(a)?.x ?? 0) - (boxByUid.get(b)?.x ?? 0));
  }

  const routes = routesOf(laidOut, kept);
  const { hops, crossingCount } = findCrossings(routes);
  const edgePaths: LayoutEdgePath[] = kept.map((e, index) => ({
    uid: e.uid,
    parentCheckUid: e.parentCheckUid,
    childCheckUid: e.childCheckUid,
    kind: e.kind,
    d: polylinePath(routes[index], hops[index]),
  }));

  const width = laidOut.width ?? o.padding * 2;
  const height = laidOut.height ?? o.padding * 2;

  return {
    cycleDetected,
    nodes: boxes,
    edges: edgePaths,
    layers,
    width,
    height,
    componentCount: countComponents(nodes, kept),
    crossingCount,
    bounds: {
      minX: 0,
      minY: 0,
      maxX: width,
      maxY: height,
    },
  };
}

type PortDirection = "in" | "out";

/**
 * portId names the port an edge of `kind` uses on `uid`. Edges sharing a port
 * share a trunk (ELK routes them as one hyperedge), so a port per kind and
 * direction keeps hard and soft dependencies on separate lines while edges of
 * the same kind still merge.
 */
function portId(uid: string, direction: PortDirection, kind: string): string {
  return `${uid}::${direction}::${kind}`;
}

/**
 * portsOf lists the ports a node needs: one per kind on its bottom side for
 * the edges leaving it (towards its dependents) and one per kind on its top
 * side for the edges entering it. Kinds are sorted so the picture does not
 * depend on the input order; ELK still orders ports along a side to minimise
 * crossings.
 */
function portsOf(uid: string, edges: LayoutInputEdge[]): ElkPort[] {
  const out = new Set<string>();
  const into = new Set<string>();
  for (const e of edges) {
    if (e.parentCheckUid === uid) out.add(e.kind);
    if (e.childCheckUid === uid) into.add(e.kind);
  }
  const port = (direction: PortDirection, kind: string): ElkPort => ({
    id: portId(uid, direction, kind),
    width: 0,
    height: 0,
    layoutOptions: { "elk.port.side": direction === "out" ? "SOUTH" : "NORTH" },
  });
  return [
    ...[...into].sort().map((kind) => port("in", kind)),
    ...[...out].sort().map((kind) => port("out", kind)),
  ];
}

/**
 * breakCycles runs Kahn's algorithm and drops one deterministic back-edge per
 * iteration until the graph is acyclic. The server prevents cycles on write
 * (checkdependencies.Service.assertNoCycle), so this only ever fires on data
 * that predates that guard or was edited directly in the database — but it
 * must fire, because the layout has to terminate.
 */
function breakCycles(edges: LayoutInputEdge[]): {
  kept: LayoutInputEdge[];
  cycleDetected: boolean;
} {
  const kept = [...edges];
  let cycleDetected = false;
  for (;;) {
    const indegree = new Map<string, number>();
    const childrenOf = new Map<string, string[]>();
    for (const e of kept) {
      indegree.set(e.childCheckUid, (indegree.get(e.childCheckUid) ?? 0) + 1);
      if (!indegree.has(e.parentCheckUid)) indegree.set(e.parentCheckUid, 0);
      const list = childrenOf.get(e.parentCheckUid) ?? [];
      list.push(e.childCheckUid);
      childrenOf.set(e.parentCheckUid, list);
    }
    const queue = [...indegree.entries()].filter(([, n]) => n === 0).map(([uid]) => uid);
    let visited = 0;
    while (queue.length > 0) {
      const uid = queue.pop() as string;
      visited++;
      for (const child of childrenOf.get(uid) ?? []) {
        const next = (indegree.get(child) ?? 0) - 1;
        indegree.set(child, next);
        if (next === 0) queue.push(child);
      }
    }
    if (visited === indegree.size) return { kept, cycleDetected };

    cycleDetected = true;
    // Deterministic victim: the lowest edge uid among edges that lie on a
    // cycle. "Still waiting" is not enough: nodes downstream of a cycle wait
    // too, and dropping their edge would erase a real dependency. An edge
    // p→c is on a cycle iff c reaches p; only stuck nodes can be on one.
    // Removing one cycle edge per pass guarantees termination.
    const stuck = new Set([...indegree.entries()].filter(([, n]) => n > 0).map(([uid]) => uid));
    const stuckChildren = new Map<string, string[]>();
    for (const e of kept) {
      if (!stuck.has(e.parentCheckUid) || !stuck.has(e.childCheckUid)) continue;
      const list = stuckChildren.get(e.parentCheckUid) ?? [];
      list.push(e.childCheckUid);
      stuckChildren.set(e.parentCheckUid, list);
    }
    const reaches = (from: string, to: string): boolean => {
      const seen = new Set<string>([from]);
      const stack = [from];
      while (stack.length > 0) {
        const uid = stack.pop() as string;
        if (uid === to) return true;
        for (const child of stuckChildren.get(uid) ?? []) {
          if (!seen.has(child)) {
            seen.add(child);
            stack.push(child);
          }
        }
      }
      return false;
    };
    const victim = [...kept]
      .filter((e) => stuck.has(e.parentCheckUid) && stuck.has(e.childCheckUid))
      .sort((a, b) => (a.uid < b.uid ? -1 : a.uid > b.uid ? 1 : 0))
      .find((e) => reaches(e.childCheckUid, e.parentCheckUid));
    if (!victim) return { kept, cycleDetected };
    kept.splice(kept.indexOf(victim), 1);
  }
}

function countComponents(nodes: LayoutInputNode[], edges: LayoutInputEdge[]): number {
  const parent = new Map<string, string>();
  const find = (uid: string): string => {
    let root = uid;
    while (parent.get(root) !== undefined && parent.get(root) !== root) {
      root = parent.get(root) as string;
    }
    return root;
  };
  for (const n of nodes) parent.set(n.uid, n.uid);
  for (const e of edges) {
    const a = find(e.parentCheckUid);
    const b = find(e.childCheckUid);
    if (a !== b) parent.set(a, b);
  }
  const roots = new Set<string>();
  for (const n of nodes) roots.add(find(n.uid));
  return roots.size;
}

type Point = { x: number; y: number };

/**
 * The crossing-minimisation settings tried in turn (see layoutDependencyTree).
 * First, the historical one: input order as a soft constraint. Then ELK's
 * thorough sweep (100 rounds instead of 7, plus a two-sided greedy switch)
 * without that constraint, with two random seeds.
 */
const CROSSING_STRATEGIES: Array<Record<string, string>> = [
  { "elk.layered.considerModelOrder.strategy": "NODES_AND_EDGES" },
  ...["1", "2"].map((seed) => ({
    "elk.layered.thoroughness": "100",
    "elk.layered.crossingMinimization.greedySwitch.type": "TWO_SIDED",
    "elk.randomSeed": seed,
  })),
];

/** Above this many cards, only the first strategy runs (a layout takes seconds). */
const MAX_NODES_FOR_STRATEGY_SEARCH = 150;

/** routesOf reads each kept edge's orthogonal route out of an ELK result. */
function routesOf(laidOut: ElkNode, kept: LayoutInputEdge[]): Point[][] {
  const elkEdgeById = new Map((laidOut.edges ?? []).map((e) => [e.id, e as ElkExtendedEdge]));
  return kept.map((e) => {
    const points: Point[] = [];
    for (const section of elkEdgeById.get(e.uid)?.sections ?? []) {
      points.push(section.startPoint);
      for (const bend of section.bendPoints ?? []) points.push(bend);
      points.push(section.endPoint);
    }
    return points;
  });
}

/** Radius of the half circle drawn where two edges cross. */
export const HOP_RADIUS = 6;

function compareStrings(a: string, b: string): number {
  return a < b ? -1 : a > b ? 1 : 0;
}

/**
 * findCrossings finds every point where a horizontal run of one edge crosses a
 * vertical run of another, away from both runs' ends. A junction (where edges
 * of one trunk split) touches a run's end, so it is not a crossing. Each
 * crossing becomes a hop on the horizontal run: `hops[edge]` maps a segment
 * index (segment i joins points i and i+1) to the x of its hops. Hops closer
 * than one hop width are merged, since two would overlap.
 */
function findCrossings(routes: Point[][]): {
  hops: Array<Map<number, number[]>>;
  crossingCount: number;
} {
  type Segment = { edge: number; index: number; a: Point; b: Point };
  const horizontal: Segment[] = [];
  const vertical: Segment[] = [];
  routes.forEach((points, edge) => {
    for (let i = 1; i < points.length; i++) {
      const a = points[i - 1];
      const b = points[i];
      const segment = { edge, index: i - 1, a, b };
      if (Math.abs(a.y - b.y) < 0.5 && Math.abs(a.x - b.x) >= 0.5) horizontal.push(segment);
      else if (Math.abs(a.x - b.x) < 0.5 && Math.abs(a.y - b.y) >= 0.5) vertical.push(segment);
    }
  });

  const hops = routes.map(() => new Map<number, number[]>());
  const points = new Set<string>();
  const clearance = HOP_RADIUS + 1;
  for (const h of horizontal) {
    const y = h.a.y;
    const minX = Math.min(h.a.x, h.b.x);
    const maxX = Math.max(h.a.x, h.b.x);
    for (const v of vertical) {
      if (v.edge === h.edge) continue;
      const x = v.a.x;
      if (x <= minX + clearance || x >= maxX - clearance) continue;
      if (y <= Math.min(v.a.y, v.b.y) + 0.5 || y >= Math.max(v.a.y, v.b.y) - 0.5) continue;
      points.add(`${Math.round(x)},${Math.round(y)}`);
      const list = hops[h.edge].get(h.index) ?? [];
      if (!list.some((other) => Math.abs(other - x) < HOP_RADIUS * 2 + 1)) list.push(x);
      hops[h.edge].set(h.index, list);
    }
  }
  return { hops, crossingCount: points.size };
}

/**
 * polylinePath renders ELK's orthogonal route as straight segments: one `H` or
 * `V` per hop keeps the output readable in devtools and lets the intersection
 * tests parse it directly. ELK already guarantees the route clears the cards
 * and gives each edge its own lane, so no smoothing is needed (or wanted).
 */
function polylinePath(points: Point[], hops: Map<number, number[]> = new Map()): string {
  if (points.length < 2) return "";
  const round = (n: number): number => Math.round(n * 10) / 10;
  let d = `M ${round(points[0].x)} ${round(points[0].y)}`;
  for (let i = 1; i < points.length; i++) {
    const previous = points[i - 1];
    const current = points[i];
    if (Math.abs(current.y - previous.y) < 0.5) {
      // A hop is a half circle over the vertical line it crosses, always
      // bulging up: sweep 1 when the run goes right, 0 when it goes left.
      const direction = current.x >= previous.x ? 1 : -1;
      const xs = [...(hops.get(i - 1) ?? [])].sort((a, b) => (a - b) * direction);
      for (const x of xs) {
        d += ` H ${round(x - direction * HOP_RADIUS)}`;
        d += ` A ${HOP_RADIUS} ${HOP_RADIUS} 0 0 ${direction > 0 ? 1 : 0} ${round(x + direction * HOP_RADIUS)} ${round(current.y)}`;
      }
      d += ` H ${round(current.x)}`;
    } else if (Math.abs(current.x - previous.x) < 0.5) {
      d += ` V ${round(current.y)}`;
    } else {
      // ELK's orthogonal router should never hand us a diagonal; draw it as a
      // two-step anyway so a diagonal can never silently become a straight
      // line across a card.
      d += ` H ${round(current.x)} V ${round(current.y)}`;
    }
  }
  return d;
}

/**
 * sampleEdgePath turns one of the emitted `d` strings back into points, so
 * tests can assert geometric properties (an edge must not cross a card) on the
 * path that is actually drawn rather than on the data it came from.
 */
export function sampleEdgePath(d: string, step = 4): Array<{ x: number; y: number }> {
  const commands = d.match(/[MHVLCA][^MHVLCA]*/g) ?? [];
  const out: Array<{ x: number; y: number }> = [];
  let x = 0;
  let y = 0;
  const push = (nx: number, ny: number): void => {
    const steps = Math.max(1, Math.ceil(Math.hypot(nx - x, ny - y) / step));
    for (let s = 1; s <= steps; s++) {
      out.push({ x: x + ((nx - x) * s) / steps, y: y + ((ny - y) * s) / steps });
    }
    x = nx;
    y = ny;
  };
  for (const command of commands) {
    const numbers = (command.slice(1).match(/-?\d+(?:\.\d+)?/g) ?? []).map(Number);
    const kind = command[0];
    if (kind === "M") {
      x = numbers[0] ?? 0;
      y = numbers[1] ?? 0;
      out.push({ x, y });
    } else if (kind === "L") {
      push(numbers[0] ?? x, numbers[1] ?? y);
    } else if (kind === "H") {
      push(numbers[0] ?? x, y);
    } else if (kind === "V") {
      push(x, numbers[0] ?? y);
    } else if (kind === "A" && numbers.length >= 7) {
      // A hop: a half circle from (x, y) to the end point, bulging to the
      // left of the direction of travel for sweep 0, to the right for sweep 1.
      const [radius, , , , sweep, ex, ey] = numbers;
      const cx = (x + ex) / 2;
      const cy = (y + ey) / 2;
      const length = Math.hypot(ex - x, ey - y) || 1;
      const ux = (ex - x) / length;
      const uy = (ey - y) / length;
      const side = sweep === 1 ? 1 : -1;
      const nx = uy * side;
      const ny = -ux * side;
      const startX = x;
      const startY = y;
      const steps = Math.max(4, Math.ceil((Math.PI * radius) / step));
      for (let s = 1; s <= steps; s++) {
        const angle = (Math.PI * s) / steps;
        out.push({
          x: cx - Math.cos(angle) * (cx - startX) + Math.sin(angle) * nx * radius,
          y: cy - Math.cos(angle) * (cy - startY) + Math.sin(angle) * ny * radius,
        });
      }
      x = ex;
      y = ey;
    } else if (kind === "C" && numbers.length >= 6) {
      // Legacy/defensive: sample the cubic.
      const [c1x, c1y, c2x, c2y, ex, ey] = numbers;
      const startX = x;
      const startY = y;
      const steps = Math.max(2, Math.ceil(Math.hypot(ex - x, ey - y) / step));
      for (let s = 1; s <= steps; s++) {
        const t = s / steps;
        const mt = 1 - t;
        out.push({
          x: mt * mt * mt * startX + 3 * mt * mt * t * c1x + 3 * mt * t * t * c2x + t * t * t * ex,
          y: mt * mt * mt * startY + 3 * mt * mt * t * c1y + 3 * mt * t * t * c2y + t * t * t * ey,
        });
      }
      x = ex;
      y = ey;
    }
  }
  return out;
}

/** Roots = nodes with no parent, i.e. nothing they depend on. */
export function rootsOf(nodes: LayoutInputNode[], edges: LayoutInputEdge[]): string[] {
  const children = new Set(edges.map((e) => e.childCheckUid));
  return nodes.filter((n) => !children.has(n.uid)).map((n) => n.uid);
}

/** What the canvas draws after collapsing: the kept subgraph plus, per kept
 * node, how many of its direct children were left out ("+N hidden"). */
export interface CollapsedView {
  nodes: LayoutInputNode[];
  edges: LayoutInputEdge[];
  hiddenByNode: Map<string, number>;
}

function adjacency(edges: LayoutInputEdge[]): {
  childrenOf: Map<string, string[]>;
  parentsOf: Map<string, string[]>;
} {
  const childrenOf = new Map<string, string[]>();
  const parentsOf = new Map<string, string[]>();
  const push = (map: Map<string, string[]>, from: string, to: string) => {
    const list = map.get(from);
    if (!list) map.set(from, [to]);
    else if (!list.includes(to)) list.push(to);
  };
  for (const e of edges) {
    push(childrenOf, e.parentCheckUid, e.childCheckUid);
    push(parentsOf, e.childCheckUid, e.parentCheckUid);
  }
  return { childrenOf, parentsOf };
}

/**
 * revealExpanded adds the direct children of every kept node the user
 * expanded (a click on its "+N hidden"), until nothing changes: a revealed
 * child that was itself expanded earlier reveals its own children too.
 */
function revealExpanded(
  kept: Set<string>,
  childrenOf: Map<string, string[]>,
  expanded: ReadonlySet<string>,
): void {
  const queue = [...kept].filter((uid) => expanded.has(uid));
  while (queue.length > 0) {
    const uid = queue.pop() as string;
    for (const child of childrenOf.get(uid) ?? []) {
      if (kept.has(child)) continue;
      kept.add(child);
      if (expanded.has(child)) queue.push(child);
    }
  }
}

function finishView(
  nodes: LayoutInputNode[],
  edges: LayoutInputEdge[],
  kept: Set<string>,
  childrenOf: Map<string, string[]>,
  countHidden: (uid: string) => boolean,
): CollapsedView {
  const hiddenByNode = new Map<string, number>();
  for (const uid of kept) {
    if (!countHidden(uid)) continue;
    const dropped = (childrenOf.get(uid) ?? []).filter((c) => !kept.has(c)).length;
    if (dropped > 0) hiddenByNode.set(uid, dropped);
  }
  return {
    nodes: nodes.filter((n) => kept.has(n.uid)),
    edges: edges.filter((e) => kept.has(e.parentCheckUid) && kept.has(e.childCheckUid)),
    hiddenByNode,
  };
}

/**
 * collapseToDepth keeps the nodes within `depth` levels of a root and reports,
 * per kept node, how many of its direct children were dropped — the "+N hidden"
 * affordance. Breadth-first from the roots, so the count is exact even when a
 * node is reachable by several paths. `expanded` lists the nodes whose hidden
 * children the user asked to see.
 */
export function collapseToDepth(
  nodes: LayoutInputNode[],
  edges: LayoutInputEdge[],
  depth: number,
  expanded: ReadonlySet<string> = new Set(),
): CollapsedView {
  const { childrenOf } = adjacency(edges);

  const level = new Map<string, number>();
  const queue = rootsOf(nodes, edges).map((uid) => ({ uid, level: 0 }));
  for (const start of queue) level.set(start.uid, 0);
  // Levels are computed for the WHOLE reachable graph, then filtered by depth.
  // Stopping the walk at `depth` would leave deeper nodes "unlevelled" and the
  // orphan guard below would keep them, so collapsing would hide nothing.
  while (queue.length > 0) {
    const { uid, level: current } = queue.shift() as { uid: string; level: number };
    for (const child of childrenOf.get(uid) ?? []) {
      if (!level.has(child)) {
        level.set(child, current + 1);
        queue.push({ uid: child, level: current + 1 });
      }
    }
  }

  const kept = new Set([...level.entries()].filter(([, l]) => l <= depth).map(([uid]) => uid));
  // Nodes unreachable from any root (a cycle broken elsewhere) are kept, so
  // collapsing never hides a check entirely.
  for (const n of nodes) if (!level.has(n.uid)) kept.add(n.uid);
  revealExpanded(kept, childrenOf, expanded);

  return finishView(nodes, edges, kept, childrenOf, () => true);
}

/**
 * focusNeighborhood is focus mode (spec §"Scale and interaction model"): the
 * focused node, its ancestors and its descendants, up to `levels` each way
 * (Infinity = all of them, which is what "Expand all" means while focused).
 * Descendants cut off by the level limit show up as "+N hidden" on their
 * parent, exactly as in the default view, and expand the same way. Ancestors'
 * other children are not counted: they are unrelated to the focused node.
 */
export function focusNeighborhood(
  nodes: LayoutInputNode[],
  edges: LayoutInputEdge[],
  focusUid: string,
  levels: number,
  expanded: ReadonlySet<string> = new Set(),
): CollapsedView {
  const { childrenOf, parentsOf } = adjacency(edges);
  const kept = new Set<string>([focusUid]);
  const descendants = new Set<string>([focusUid]);
  const walk = (adj: Map<string, string[]>, side: Set<string> | null) => {
    let front = [focusUid];
    for (let level = 0; level < levels && front.length > 0; level++) {
      const next: string[] = [];
      for (const uid of front) {
        for (const nb of adj.get(uid) ?? []) {
          if (side) side.add(nb);
          if (!kept.has(nb)) {
            kept.add(nb);
            next.push(nb);
          }
        }
      }
      front = next;
    }
  };
  walk(parentsOf, null);
  walk(childrenOf, descendants);
  // Expanding only ever reveals descendants of the focused node.
  const before = new Set(kept);
  revealExpanded(kept, childrenOf, new Set([...expanded].filter((uid) => descendants.has(uid))));
  for (const uid of kept) if (!before.has(uid)) descendants.add(uid);

  return finishView(nodes, edges, kept, childrenOf, (uid) => descendants.has(uid));
}

/** Exported for tests: the card size the caller asked for, resolved. */
export function resolvedOptions(opts: LayoutOptions = {}): Required<LayoutOptions> {
  return { ...DEFAULT_LAYOUT_OPTIONS, ...opts };
}

/** Kept for callers that only need the uid→box lookup. */
export function boxesByUid(layout: LayoutResult): Map<string, LayoutBox> {
  return new Map(layout.nodes.map((b) => [b.uid, b]));
}

// Re-exported so a caller can name the type of a node list without importing
// the input/output pair separately.
export type LayoutNodeList = LayoutInputNode[];
export type LayoutEdgeList = LayoutInputEdge[];
