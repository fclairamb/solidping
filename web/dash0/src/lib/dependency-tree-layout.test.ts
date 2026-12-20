import { describe, expect, it } from "vitest";

import {
  collapseToDepth,
  focusNeighborhood,
  HOP_RADIUS,
  layoutDependencyTree,
  rootsOf,
  sampleEdgePath,
  type LayoutBox,
  type LayoutInputEdge,
  type LayoutInputNode,
  type LayoutResult,
} from "@/lib/dependency-tree-layout";

// The geometry comes from ELK (layered, DOWN, splines), so these tests assert
// the properties an operator can see, not the internals of a layout heuristic:
// cards never overlap, an edge never runs across a card, dependencies always
// point downward, and the same graph always produces the same picture. The
// previous hand-rolled module failed the second one (a multi-layer edge was
// drawn straight through an intermediate card) and produced long shared rails
// that read as crossings — see spec 2026-12-06-01.

/** Crossings of the 20-check fixture below, with the current ELK settings. */
const CROSSINGS_20_CHECKS = 7;

function node(name: string): LayoutInputNode {
  return { uid: `u-${name}`, name };
}

function edge(parent: string, child: string, kind = "hard"): LayoutInputEdge {
  return {
    uid: `e-${parent}>${child}`,
    parentCheckUid: `u-${parent}`,
    childCheckUid: `u-${child}`,
    kind,
  };
}

function boxByUid(layout: LayoutResult): Map<string, LayoutBox> {
  return new Map(layout.nodes.map((b) => [b.uid, b]));
}

/** Rectangles overlap if they share more than a border pixel. */
function overlaps(a: LayoutBox, b: LayoutBox): boolean {
  return (
    a.x < b.x + b.width - 1 &&
    a.x + a.width - 1 > b.x &&
    a.y < b.y + b.height - 1 &&
    a.y + a.height - 1 > b.y
  );
}

/**
 * Counts how many sampled points of every edge path fall inside a card that is
 * not one of that edge's own endpoints — i.e. "a line runs across a service
 * box", the visible defect this routing exists to prevent.
 */
function edgeNodeIntersections(
  layout: LayoutResult,
  edges: LayoutInputEdge[],
): string[] {
  const ownEnds = new Map(edges.map((e) => [e.uid, [e.parentCheckUid, e.childCheckUid]]));
  const hits: string[] = [];
  for (const path of layout.edges) {
    const own = ownEnds.get(path.uid) ?? [];
    for (const point of sampleEdgePath(path.d, 3)) {
      for (const box of layout.nodes) {
        if (own.includes(box.uid)) continue;
        const inside =
          point.x > box.x + 2 &&
          point.x < box.x + box.width - 2 &&
          point.y > box.y + 2 &&
          point.y < box.y + box.height - 2;
        if (inside) {
          hits.push(`${path.uid} → ${box.uid}`);
          break;
        }
      }
    }
  }
  return hits;
}

describe("layoutDependencyTree — topology", () => {
  it("places dependents below the checks they depend on (top→bottom)", async () => {
    const nodes = [node("db"), node("api"), node("web")];
    const layout = await layoutDependencyTree(nodes, [edge("db", "api"), edge("api", "web")]);
    const boxes = boxByUid(layout);

    // The whole point of the direction change: a dependency points downward.
    expect(boxes.get("u-db")!.layer).toBeLessThan(boxes.get("u-api")!.layer);
    expect(boxes.get("u-api")!.layer).toBeLessThan(boxes.get("u-web")!.layer);
    expect(boxes.get("u-db")!.y).toBeLessThan(boxes.get("u-web")!.y);
    expect(layout.layers).toHaveLength(3);
  });

  it("renders a chain and a diamond with the right ranks", async () => {
    const nodes = [node("a"), node("b"), node("c"), node("d")];
    const layout = await layoutDependencyTree(nodes, [
      edge("a", "b"),
      edge("a", "c"),
      edge("b", "d"),
      edge("c", "d"),
    ]);
    const boxes = boxByUid(layout);

    expect(layout.nodes).toHaveLength(4);
    expect(layout.edges).toHaveLength(4);
    expect(boxes.get("u-b")!.layer).toBe(boxes.get("u-c")!.layer);
    expect(boxes.get("u-d")!.layer).toBeGreaterThan(boxes.get("u-b")!.layer);
    expect(layout.componentCount).toBe(1);
  });

  it("keeps disconnected components on the canvas and counts them", async () => {
    const nodes = [node("a"), node("b"), node("c"), node("d")];
    const layout = await layoutDependencyTree(nodes, [edge("a", "b"), edge("c", "d")]);
    expect(layout.nodes).toHaveLength(4);
    expect(layout.componentCount).toBe(2);
  });
});

describe("layoutDependencyTree — lines do not hug the cards", () => {
  // Owner feedback: a route that turns almost flush with the card it just left
  // reads as a border, not as a separate line. ELK's default (10px) does that.
  it("turns at least 24px below the card it left, and above the card it enters", async () => {
    const nodes = [node("db"), node("api"), node("web"), node("jobs")];
    const edges = [edge("db", "api"), edge("api", "web"), edge("api", "jobs")];
    const layout = await layoutDependencyTree(nodes, edges);
    const boxes = boxByUid(layout);

    for (const path of layout.edges) {
      const parent = boxes.get(path.parentCheckUid)!;
      const child = boxes.get(path.childCheckUid)!;
      const samples = sampleEdgePath(path.d, 1);
      // First sample that is already below the parent card and moving sideways.
      for (let i = 1; i < samples.length; i++) {
        const previous = samples[i - 1];
        const current = samples[i];
        const horizontal = Math.abs(current.y - previous.y) < 0.01;
        if (!horizontal || current.y <= parent.y + parent.height) continue;
        expect(current.y - (parent.y + parent.height)).toBeGreaterThanOrEqual(24);
        // …and it must not hug the card it is heading into either.
        expect(child.y - current.y).toBeGreaterThanOrEqual(24);
        break;
      }
    }
  });
});

describe("layoutDependencyTree — hard and soft edges stay apart", () => {
  // Issue #1371: merged edges used to share one trunk whatever their kind, so
  // the solid hard line was drawn over the dashed soft one and the two could
  // not be told apart. A crossing shares a point or two; an overlap shares a
  // run of them.
  function sharedPoints(layout: LayoutResult, a: string, b: string): number {
    const pointsOf = (uid: string) => {
      const path = layout.edges.find((e) => e.uid === uid)!;
      return new Set(sampleEdgePath(path.d, 1).map((p) => `${Math.round(p.x)},${Math.round(p.y)}`));
    };
    const first = pointsOf(a);
    let shared = 0;
    for (const point of pointsOf(b)) if (first.has(point)) shared++;
    return shared;
  }

  it("never draws a hard and a soft edge on the same segment", async () => {
    const nodes = [node("db"), node("cache"), node("api"), node("web"), node("jobs"), node("cron")];
    const edges = [
      // db has hard and soft dependents: two trunks leaving the same card.
      edge("db", "api"),
      edge("db", "jobs"),
      edge("db", "web", "soft"),
      edge("db", "cron", "soft"),
      // web depends on api (hard) and on cache (soft): two trunks entering it.
      edge("api", "web"),
      edge("cache", "web", "soft"),
    ];
    const layout = await layoutDependencyTree(nodes, edges);
    const hard = edges.filter((e) => e.kind === "hard");
    const soft = edges.filter((e) => e.kind === "soft");
    for (const h of hard) {
      for (const s of soft) {
        expect(sharedPoints(layout, h.uid, s.uid), `${h.uid} vs ${s.uid}`).toBeLessThanOrEqual(3);
      }
    }
    expect(edgeNodeIntersections(layout, edges)).toEqual([]);
  });

  it("still merges edges of the same kind into one trunk", async () => {
    const nodes = [node("db"), node("api"), node("jobs")];
    const edges = [edge("db", "api"), edge("db", "jobs")];
    const layout = await layoutDependencyTree(nodes, edges);
    // Both leave db through the same port, so their first run is shared.
    expect(sharedPoints(layout, edges[0].uid, edges[1].uid)).toBeGreaterThan(10);
  });
});

describe("layoutDependencyTree — no card is ever drawn over", () => {
  it("routes every edge clear of the cards it passes (multi-rank edges included)", async () => {
    const nodes = [
      node("db"),
      node("cache"),
      node("queue"),
      node("api"),
      node("web"),
      node("workers"),
      node("report"),
    ];
    const edges = [
      edge("db", "api"),
      edge("cache", "api", "soft"),
      edge("api", "web"),
      edge("queue", "workers"),
      edge("db", "queue"),
      // Three edges that skip a rank: the exact shape that used to be drawn
      // straight through the intermediate card.
      edge("db", "web", "soft"),
      edge("db", "report"),
      edge("cache", "report", "soft"),
    ];
    const layout = await layoutDependencyTree(nodes, edges);

    expect(edgeNodeIntersections(layout, edges)).toEqual([]);
  });

  it("keeps 200 nodes overlap-free and clear of edges", async () => {
    // 10 ranks × 20 nodes, plus every fifth node connected one and two ranks up.
    const nodes: LayoutInputNode[] = [];
    const edges: LayoutInputEdge[] = [];
    for (let rank = 0; rank < 10; rank++) {
      for (let i = 0; i < 20; i++) nodes.push(node(`r${rank}n${i}`));
    }
    for (let rank = 1; rank < 10; rank++) {
      for (let i = 0; i < 20; i++) {
        edges.push(edge(`r${rank - 1}n${i}`, `r${rank}n${i}`));
        if (i % 5 === 0 && rank >= 2) {
          edges.push(edge(`r${rank - 2}n${(i + 1) % 20}`, `r${rank}n${i}`, "soft"));
        }
      }
    }
    const layout = await layoutDependencyTree(nodes, edges);

    expect(layout.nodes).toHaveLength(200);
    for (let i = 0; i < layout.nodes.length; i++) {
      for (let j = i + 1; j < layout.nodes.length; j++) {
        expect(overlaps(layout.nodes[i], layout.nodes[j]), `overlap ${i}/${j}`).toBe(false);
      }
    }
    expect(edgeNodeIntersections(layout, edges)).toEqual([]);
  });
});

describe("layoutDependencyTree — crossings", () => {
  // A fixed pseudo-random DAG: 20 checks, 30 edges, a third of them soft.
  // Edges always point from a lower to a higher index, so it has no cycle.
  function fixtureDag(count: number, edgeCount: number, seed: number) {
    let state = seed;
    const random = () => {
      state = (state * 1103515245 + 12345) & 0x7fffffff;
      return state / 0x7fffffff;
    };
    const nodes = Array.from({ length: count }, (_, i) => node(`n${String(i).padStart(2, "0")}`));
    const seen = new Set<string>();
    const edges: LayoutInputEdge[] = [];
    while (edges.length < edgeCount) {
      const a = Math.floor(random() * count);
      const b = Math.floor(random() * count);
      if (a === b) continue;
      const parent = nodes[Math.min(a, b)].name;
      const child = nodes[Math.max(a, b)].name;
      if (seen.has(`${parent}>${child}`)) continue;
      seen.add(`${parent}>${child}`);
      edges.push(edge(parent, child, random() < 0.35 ? "soft" : "hard"));
    }
    return { nodes, edges };
  }

  it("keeps crossings down on a 20-check graph", async () => {
    // Measured: 12 crossings with the model-order strategy alone, 7 when the
    // thorough sweep is tried too. Pinned so a change that brings them back
    // fails here.
    const { nodes, edges } = fixtureDag(20, 30, 2);
    const layout = await layoutDependencyTree(nodes, edges);
    expect(layout.crossingCount).toBeLessThanOrEqual(CROSSINGS_20_CHECKS);
    expect(edgeNodeIntersections(layout, edges)).toEqual([]);
  });

  it("draws a hop on the horizontal line at every crossing", async () => {
    const { nodes, edges } = fixtureDag(20, 30, 2);
    const layout = await layoutDependencyTree(nodes, edges);
    expect(layout.crossingCount).toBeGreaterThan(0);
    const hops = layout.edges.reduce((sum, e) => sum + (e.d.match(/ A /g)?.length ?? 0), 0);
    // A crossing on a trunk shared by several edges is drawn once per edge.
    expect(hops).toBeGreaterThanOrEqual(layout.crossingCount);
    // A hop bulges up by its radius: some sampled point of a hopping edge
    // sits above the line it is drawn on.
    const hopping = layout.edges.find((e) => e.d.includes(" A "))!;
    const [before] = hopping.d.split(" A ");
    const lineY = sampleEdgePath(before).at(-1)!.y;
    expect(Math.min(...sampleEdgePath(hopping.d, 1).map((p) => p.y))).toBeLessThan(lineY - HOP_RADIUS + 1);
  });

  it("does not hop at a junction where edges of one trunk split", async () => {
    const nodes = [node("db"), node("api"), node("web"), node("jobs")];
    const edges = [edge("db", "api"), edge("db", "web"), edge("db", "jobs")];
    const layout = await layoutDependencyTree(nodes, edges);
    expect(layout.crossingCount).toBe(0);
    for (const path of layout.edges) expect(path.d).not.toContain(" A ");
  });
});

describe("layoutDependencyTree — determinism", () => {
  it("produces the same picture when the input arrays are shuffled", async () => {
    const nodes = [node("db"), node("cache"), node("api"), node("web"), node("jobs")];
    const edges = [
      edge("db", "api"),
      edge("cache", "api", "soft"),
      edge("api", "web"),
      edge("api", "jobs"),
    ];
    const first = await layoutDependencyTree(nodes, edges);
    const shuffledNodes = [nodes[3], nodes[0], nodes[4], nodes[2], nodes[1]];
    const shuffledEdges = [edges[2], edges[0], edges[3], edges[1]];
    const second = await layoutDependencyTree(shuffledNodes, shuffledEdges);

    const a = boxByUid(first);
    const b = boxByUid(second);
    for (const uid of a.keys()) {
      expect(b.get(uid)?.x).toBeCloseTo(a.get(uid)!.x, 3);
      expect(b.get(uid)?.y).toBeCloseTo(a.get(uid)!.y, 3);
      expect(b.get(uid)?.layer).toBe(a.get(uid)!.layer);
    }
    expect(second.edges.map((e) => e.uid).sort()).toEqual(first.edges.map((e) => e.uid).sort());
  });
});

describe("layoutDependencyTree — degenerate input and bad data", () => {
  it("handles an empty graph", async () => {
    const layout = await layoutDependencyTree([], []);
    expect(layout.nodes).toEqual([]);
    expect(layout.width).toBe(0);
    expect(layout.height).toBe(0);
    expect(layout.cycleDetected).toBe(false);
  });

  it("handles a single node and a graph with no edges", async () => {
    const one = await layoutDependencyTree([node("solo")], []);
    expect(one.nodes).toHaveLength(1);
    expect(one.edges).toEqual([]);
    expect(one.layers).toEqual([["u-solo"]]);

    const three = await layoutDependencyTree([node("a"), node("b"), node("c")], []);
    expect(three.nodes).toHaveLength(3);
    expect(three.componentCount).toBe(3);
    // ELK stacks disconnected components vertically rather than pretending
    // they share a rank, so the layer count is not 1 here.
    expect(three.layers.flat().sort()).toEqual(["u-a", "u-b", "u-c"]);
  });

  it("ignores edges whose endpoints are missing instead of throwing", async () => {
    const layout = await layoutDependencyTree(
      [node("a"), node("b")],
      [edge("a", "b"), edge("a", "ghost"), edge("ghost", "b")],
    );
    expect(layout.edges).toHaveLength(1);
    expect(layout.edges[0].uid).toBe("e-a>b");
  });

  it("terminates on a cycle and reports it", async () => {
    // A cycle cannot be written through the API (the server rejects it); this
    // is the safety net for data that predates that guard.
    const nodes = [node("a"), node("b"), node("c")];
    const layout = await layoutDependencyTree(nodes, [
      edge("a", "b"),
      edge("b", "c"),
      edge("c", "a"),
    ]);
    expect(layout.cycleDetected).toBe(true);
    expect(layout.nodes).toHaveLength(3);
    // One back-edge was dropped, so two edges survive and the layout is a DAG.
    expect(layout.edges).toHaveLength(2);
  });

  it("only drops cycle edges, never a dependency downstream of the cycle", async () => {
    // b→c is not on the cycle but has the lowest uid, and c waits on the
    // cycle in Kahn's pass: it must survive.
    const downstream = { ...edge("b", "c"), uid: "a-first" };
    const layout = await layoutDependencyTree(
      [node("a"), node("b"), node("c")],
      [edge("a", "b"), edge("b", "a"), downstream],
    );
    expect(layout.cycleDetected).toBe(true);
    expect(layout.edges.map((e) => e.uid)).toContain("a-first");
    expect(layout.edges).toHaveLength(2);
  });
});

describe("rootsOf", () => {
  it("returns one root per component and none for a node with a parent", async () => {
    const nodes = [node("a"), node("b"), node("c"), node("d")];
    const edges = [edge("a", "b"), edge("c", "d")];
    expect(rootsOf(nodes, edges).sort()).toEqual(["u-a", "u-c"]);
  });
});

describe("collapseToDepth", () => {
  const nodes = ["a", "b", "c", "d", "e"].map(node);
  const edges = [edge("a", "b"), edge("b", "c"), edge("c", "d"), edge("d", "e")];

  it("keeps only the roots at depth 0 and reports the hidden children", () => {
    const result = collapseToDepth(nodes, edges, 0);
    expect(result.nodes.map((n) => n.uid)).toEqual(["u-a"]);
    expect(result.hiddenByNode.get("u-a")).toBe(1);
    expect(result.edges).toHaveLength(0);
  });

  it("keeps everything inside the depth and nothing beyond it", () => {
    const result = collapseToDepth(nodes, edges, 2);
    expect(result.nodes.map((n) => n.uid).sort()).toEqual(["u-a", "u-b", "u-c"]);
    // c's only child (d) is hidden, so the affordance is on c.
    expect(result.hiddenByNode.get("u-c")).toBe(1);
    expect(result.hiddenByNode.has("u-a")).toBe(false);
  });

  it("returns the whole graph for a depth beyond the chain", () => {
    const result = collapseToDepth(nodes, edges, 10);
    expect(result.nodes).toHaveLength(5);
    expect(result.hiddenByNode.size).toBe(0);
  });
});

describe("collapseToDepth with expanded nodes", () => {
  const nodes = ["a", "b", "c", "d", "e", "x"].map(node);
  const edges = [edge("a", "b"), edge("b", "c"), edge("c", "d"), edge("d", "e"), edge("c", "x")];

  it("shows the children of an expanded node beyond the depth", () => {
    const result = collapseToDepth(nodes, edges, 2, new Set(["u-c"]));
    expect(result.nodes.map((n) => n.uid).sort()).toEqual(["u-a", "u-b", "u-c", "u-d", "u-x"]);
    expect(result.hiddenByNode.has("u-c")).toBe(false);
    // d's own child stays hidden until d is expanded too.
    expect(result.hiddenByNode.get("u-d")).toBe(1);
  });

  it("chains expansions: an expanded node revealed by another reveals its children", () => {
    const result = collapseToDepth(nodes, edges, 2, new Set(["u-c", "u-d"]));
    expect(result.nodes).toHaveLength(6);
    expect(result.hiddenByNode.size).toBe(0);
  });

  it("ignores an expanded node that is itself hidden", () => {
    const result = collapseToDepth(nodes, edges, 1, new Set(["u-d"]));
    expect(result.nodes.map((n) => n.uid).sort()).toEqual(["u-a", "u-b"]);
  });
});

describe("focusNeighborhood", () => {
  // p1 → f → c1 → c2 → c3, and p1 → s (a sibling, unrelated to f).
  const nodes = ["p0", "p1", "f", "c1", "c2", "c3", "s"].map(node);
  const edges = [
    edge("p0", "p1"),
    edge("p1", "f"),
    edge("p1", "s"),
    edge("f", "c1"),
    edge("c1", "c2"),
    edge("c2", "c3"),
  ];

  it("keeps two levels each way and counts the hidden descendants", () => {
    const result = focusNeighborhood(nodes, edges, "u-f", 2);
    expect(result.nodes.map((n) => n.uid).sort()).toEqual(["u-c1", "u-c2", "u-f", "u-p0", "u-p1"]);
    expect(result.hiddenByNode.get("u-c2")).toBe(1);
    // The ancestor's other child is unrelated, not hidden by the limit.
    expect(result.hiddenByNode.has("u-p1")).toBe(false);
  });

  it("keeps every ancestor and descendant without a level limit", () => {
    const result = focusNeighborhood(nodes, edges, "u-f", Number.POSITIVE_INFINITY);
    expect(result.nodes).toHaveLength(6);
    expect(result.hiddenByNode.size).toBe(0);
  });

  it("expands a descendant but never an ancestor", () => {
    const deep = focusNeighborhood(nodes, edges, "u-f", 2, new Set(["u-c2"]));
    expect(deep.nodes.map((n) => n.uid)).toContain("u-c3");
    const up = focusNeighborhood(nodes, edges, "u-f", 2, new Set(["u-p1"]));
    expect(up.nodes.map((n) => n.uid)).not.toContain("u-s");
  });
});
