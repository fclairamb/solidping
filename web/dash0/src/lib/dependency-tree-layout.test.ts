import { describe, expect, it } from "vitest";

import {
  collapseToDepth,
  layoutDependencyTree,
  rootsOf,
  type LayoutBox,
  type LayoutInputEdge,
  type LayoutInputNode,
} from "@/lib/dependency-tree-layout";

// Helper builders keep the graphs below readable: nodes are named so that
// plain name ordering is predictable (the barycenter heuristic starts from a
// name sort), and edges carry uid `parent>child` so cycle tests can predict
// which back-edge gets dropped (the lexicographically lowest edge uid).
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

function boxByUid(result: { nodes: LayoutBox[] }): Map<string, LayoutBox> {
  return new Map(result.nodes.map((b) => [b.uid, b]));
}

// boxesAreDisjoint asserts the spec's core invariant: node overlap is
// impossible by construction because every node owns a distinct grid slot.
// Any pair of boxes whose rectangles intersect (strictly, so shared gaps are
// fine) is a layout bug.
function boxesAreDisjoint(boxes: LayoutBox[]): boolean {
  for (let i = 0; i < boxes.length; i++) {
    for (let j = i + 1; j < boxes.length; j++) {
      const a = boxes[i];
      const b = boxes[j];
      const overlapX = a.x < b.x + b.width && b.x < a.x + a.width;
      const overlapY = a.y < b.y + b.height && b.y < a.y + a.height;
      if (overlapX && overlapY) return false;
    }
  }
  return true;
}

// countCrossings counts edge crossings between each consecutive layer pair,
// using the position of each endpoint inside its layer's `layers` ordering.
// Used to sanity-check that barycenter sweeps never make ordering worse than
// the deterministic name-ordered starting point.
function countCrossings(result: ReturnType<typeof layoutDependencyTree>): number {
  const slot = new Map<string, { layer: number; index: number }>();
  result.layers.forEach((layer, layerIndex) => {
    layer.forEach((uid, index) => slot.set(uid, { layer: layerIndex, index }));
  });
  let crossings = 0;
  const edgesBetween = (fromLayer: number) =>
    result.edges.filter((e) => {
      const p = slot.get(e.parentCheckUid);
      const c = slot.get(e.childCheckUid);
      return p?.layer === fromLayer && c?.layer === fromLayer + 1;
    });
  for (let li = 0; li < result.layers.length - 1; li++) {
    const es = edgesBetween(li);
    for (let i = 0; i < es.length; i++) {
      for (let j = i + 1; j < es.length; j++) {
        const a = es[i];
        const b = es[j];
        if (a.parentCheckUid === b.parentCheckUid || a.childCheckUid === b.childCheckUid) {
          continue; // shared endpoint edges cannot cross
        }
        const pa = slot.get(a.parentCheckUid)?.index ?? 0;
        const pb = slot.get(b.parentCheckUid)?.index ?? 0;
        const ca = slot.get(a.childCheckUid)?.index ?? 0;
        const cb = slot.get(b.childCheckUid)?.index ?? 0;
        if ((pa - pb) * (ca - cb) < 0) crossings++;
      }
    }
  }
  return crossings;
}

describe("layoutDependencyTree — basic shapes", () => {
  it("lays a 3-node chain A→B→C one node per layer with monotonic x", () => {
    const result = layoutDependencyTree(
      [node("A"), node("B"), node("C")],
      [edge("A", "B"), edge("B", "C")],
    );
    expect(result.layers).toEqual([["u-A"], ["u-B"], ["u-C"]]);
    expect(result.nodes).toHaveLength(3);
    expect(result.edges).toHaveLength(2);
    const boxes = boxByUid(result);
    expect(boxes.get("u-A")?.x).toBeLessThan(boxes.get("u-B")?.x ?? 0);
    expect(boxes.get("u-B")?.x).toBeLessThan(boxes.get("u-C")?.x ?? 0);
    expect(result.cycleDetected).toBe(false);
    expect(boxesAreDisjoint(result.nodes)).toBe(true);
  });

  it("lays a diamond with A at layer 0, B/C at layer 1, D at layer 2", () => {
    const result = layoutDependencyTree(
      [node("A"), node("B"), node("C"), node("D")],
      [edge("A", "B"), edge("A", "C"), edge("B", "D"), edge("C", "D")],
    );
    expect(result.layers.map((l) => l.length)).toEqual([1, 2, 1]);
    expect(result.layers[0]).toEqual(["u-A"]);
    expect(result.layers[2]).toEqual(["u-D"]);
    const boxes = boxByUid(result);
    expect(boxes.get("u-A")?.layer).toBe(0);
    expect(boxes.get("u-B")?.layer).toBe(1);
    expect(boxes.get("u-C")?.layer).toBe(1);
    expect(boxes.get("u-D")?.layer).toBe(2);
  });

  it("stacks edge-less nodes at layer 0", () => {
    const result = layoutDependencyTree([node("A"), node("B"), node("C")], []);
    expect(result.layers).toEqual([["u-A", "u-B", "u-C"]]);
    const boxes = boxByUid(result);
    expect(boxes.get("u-A")?.y).toBeLessThan(boxes.get("u-B")?.y ?? 0);
    expect(boxes.get("u-B")?.y).toBeLessThan(boxes.get("u-C")?.y ?? 0);
    expect(result.edges).toEqual([]);
    expect(boxesAreDisjoint(result.nodes)).toBe(true);
  });

  it("handles empty input", () => {
    const result = layoutDependencyTree([], []);
    expect(result.nodes).toEqual([]);
    expect(result.edges).toEqual([]);
    expect(result.layers).toEqual([]);
    expect(result.width).toBe(0);
    expect(result.height).toBe(0);
    expect(result.componentCount).toBe(0);
    expect(result.cycleDetected).toBe(false);
  });

  it("handles a single node", () => {
    const result = layoutDependencyTree([node("A")], []);
    expect(result.nodes).toHaveLength(1);
    const box = result.nodes[0];
    expect(box).toMatchObject({ x: 24, y: 24, width: 180, height: 56, layer: 0 });
    expect(result.width).toBe(24 + 180 + 24);
    expect(result.height).toBe(24 + 56 + 24);
  });

  it("grows the canvas for a very wide layer", () => {
    const many = Array.from({ length: 50 }, (_, i) => node(`n${String(i).padStart(2, "0")}`));
    const result = layoutDependencyTree(many, []);
    expect(result.layers[0]).toHaveLength(50);
    expect(result.height).toBeGreaterThan(50 * 56);
  });
});

describe("layoutDependencyTree — components", () => {
  it("counts 2 for two disconnected chains", () => {
    const result = layoutDependencyTree(
      [node("A"), node("B"), node("C"), node("D")],
      [edge("A", "B"), edge("C", "D")],
    );
    expect(result.componentCount).toBe(2);
    expect(boxesAreDisjoint(result.nodes)).toBe(true);
    expect(result.edges).toHaveLength(2);
  });

  it("packs components as consecutive blocks with componentGap separation", () => {
    const result = layoutDependencyTree(
      [node("A"), node("B"), node("X"), node("Y")],
      [edge("A", "B"), edge("X", "Y")],
    );
    // Components are keyed by lowest member uid: A-block first, X-block second.
    expect(result.layers[0]).toEqual(["u-A", "u-X"]);
    expect(result.layers[1]).toEqual(["u-B", "u-Y"]);
    const boxes = boxByUid(result);
    // Same layer, different component → nodeGap + componentGap (32 + 64).
    expect((boxes.get("u-X")?.y ?? 0) - (boxes.get("u-A")?.y ?? 0)).toBe(152);
    // The second component's block stays one componentGap lower in every
    // layer, so the blocks never interleave.
    expect((boxes.get("u-Y")?.y ?? 0) - (boxes.get("u-B")?.y ?? 0)).toBe(152);
    expect(boxesAreDisjoint(result.nodes)).toBe(true);
  });
});

describe("layoutDependencyTree — cycle safety net", () => {
  it("drops one back-edge on A→B→C→A, terminates, keeps all nodes", () => {
    const result = layoutDependencyTree(
      [node("C"), node("A"), node("B")],
      [edge("A", "B"), edge("B", "C"), edge("C", "A")],
    );
    expect(result.cycleDetected).toBe(true);
    expect(result.nodes).toHaveLength(3);
    // The lowest edge uid is e-A>B, so that edge is dropped.
    expect(result.edges).toHaveLength(2);
    expect(result.edges.map((e) => e.uid).sort()).toEqual(["e-B>C", "e-C>A"]);
    expect(boxesAreDisjoint(result.nodes)).toBe(true);
  });

  it("handles a self-loop without crashing", () => {
    const result = layoutDependencyTree(
      [node("A"), node("B")],
      [edge("A", "A"), edge("A", "B")],
    );
    expect(result.cycleDetected).toBe(true);
    expect(result.nodes).toHaveLength(2);
    expect(result.edges).toHaveLength(1);
  });
});

describe("layoutDependencyTree — orphan edges", () => {
  it("ignores edges whose endpoint is missing instead of throwing", () => {
    const orphan: LayoutInputEdge = {
      uid: "e-orphan",
      parentCheckUid: "u-A",
      childCheckUid: "u-ghost",
      kind: "hard",
    };
    const result = layoutDependencyTree([node("A"), node("B")], [edge("A", "B"), orphan]);
    expect(result.nodes).toHaveLength(2);
    expect(result.edges).toHaveLength(1);
    expect(result.layers).toEqual([["u-A"], ["u-B"]]);
  });
});

describe("layoutDependencyTree — no overlaps and determinism", () => {
  // 10 layers × 20 nodes with dense deterministic edges (two children per
  // node, indices derived arithmetically so the graph is repeatable).
  function denseGraph(): { nodes: LayoutInputNode[]; edges: LayoutInputEdge[] } {
    const nodes: LayoutInputNode[] = [];
    const edges: LayoutInputEdge[] = [];
    for (let l = 0; l < 10; l++) {
      for (let i = 0; i < 20; i++) {
        nodes.push(node(`L${l}N${String(i).padStart(2, "0")}`));
      }
    }
    for (let l = 0; l < 9; l++) {
      for (let i = 0; i < 20; i++) {
        const parent = `L${l}N${String(i).padStart(2, "0")}`;
        edges.push(
          edge(parent, `L${l + 1}N${String((i + l) % 20).padStart(2, "0")}`),
          edge(parent, `L${l + 1}N${String((i * 7 + l * 3) % 20).padStart(2, "0")}`),
        );
      }
    }
    return { nodes, edges };
  }

  it("keeps all 200 boxes disjoint in a dense generated graph", () => {
    const { nodes, edges } = denseGraph();
    const result = layoutDependencyTree(nodes, edges);
    expect(result.nodes).toHaveLength(200);
    expect(result.layers).toHaveLength(10);
    expect(boxesAreDisjoint(result.nodes)).toBe(true);
    expect(result.cycleDetected).toBe(false);
  });

  it("produces identical output regardless of input array order", () => {
    const { nodes, edges } = denseGraph();
    const a = layoutDependencyTree(nodes, edges);
    const shuffledNodes = [...nodes].reverse();
    const shuffledEdges = [...edges].reverse();
    const b = layoutDependencyTree(shuffledNodes, shuffledEdges);
    expect(boxByUid(a)).toEqual(boxByUid(b));
    expect(a.edges.map((e) => e.uid)).toEqual(b.edges.map((e) => e.uid));
    expect(a.layers).toEqual(b.layers);
    expect(a.width).toBe(b.width);
    expect(a.height).toBe(b.height);
    expect(boxesAreDisjoint(b.nodes)).toBe(true);
  });
});

describe("layoutDependencyTree — barycenter ordering", () => {
  it("resolves a crossing that plain name order produces", () => {
    // p1→c2 and p2→c1 cross when both layers are name-ordered. A shared root
    // keeps everything in one component, so block packing cannot "fix" the
    // crossing for free — only the barycenter sweep can. The sweeps must
    // never end up worse than the initial ordering.
    const nodes = [node("r"), node("p1"), node("p2"), node("c1"), node("c2")];
    const edges = [
      edge("r", "p1"),
      edge("r", "p2"),
      edge("p1", "c2"),
      edge("p2", "c1"),
    ];
    const result = layoutDependencyTree(nodes, edges);
    const nameOrdered = layoutDependencyTree(nodes, edges, { barycenterPasses: 0 });
    expect(countCrossings(nameOrdered)).toBe(1);
    expect(countCrossings(result)).toBe(0);
    expect(result.layers[2]).toEqual(["u-c2", "u-c1"]);
    expect(boxesAreDisjoint(result.nodes)).toBe(true);
  });
});

describe("layoutDependencyTree — multi-layer edge routing (dummy vertices)", () => {
  // Parse an orthogonal `d` (only M/H/V commands are emitted) into segments.
  function parseSegments(d: string): Array<{ x1: number; y1: number; x2: number; y2: number }> {
    const tokens = [...d.matchAll(/([MHV])\s+(-?[\d.]+)/g)];
    let x = 0;
    let y = 0;
    const segments: Array<{ x1: number; y1: number; x2: number; y2: number }> = [];
    for (const [, cmd, arg] of tokens) {
      const v = Number(arg);
      const nx = cmd === "V" ? x : v;
      const ny = cmd === "V" ? v : y;
      segments.push({ x1: x, y1: y, x2: nx, y2: ny });
      x = nx;
      y = ny;
    }
    return segments;
  }

  // Does an axis-aligned segment touch the (2px-shrunk) rectangle? Shrinking
  // keeps an edge's own start/end — which lie exactly on its endpoint boxes'
  // borders — from counting as a self-intersection.
  function segmentHitsRect(
    s: { x1: number; y1: number; x2: number; y2: number },
    r: { x: number; y: number; width: number; height: number },
    shrink = 2,
  ): boolean {
    const rx0 = r.x + shrink;
    const ry0 = r.y + shrink;
    const rx1 = r.x + r.width - shrink;
    const ry1 = r.y + r.height - shrink;
    const loX = Math.min(s.x1, s.x2);
    const hiX = Math.max(s.x1, s.x2);
    const loY = Math.min(s.y1, s.y2);
    const hiY = Math.max(s.y1, s.y2);
    if (s.y1 === s.y2) {
      return s.y1 >= ry0 && s.y1 <= ry1 && loX <= rx1 && hiX >= rx0;
    }
    if (s.x1 === s.x2) {
      return s.x1 >= rx0 && s.x1 <= rx1 && loY <= ry1 && hiY >= ry0;
    }
    return false; // the router only emits axis-aligned segments
  }

  // The regression sweep, in the owner's terms: "no edge path intersects a
  // node box". Every segment of every edge is checked against every node box
  // except the edge's own endpoints.
  function edgeNodeIntersections(
    result: ReturnType<typeof layoutDependencyTree>,
  ): string[] {
    const boxes = boxByUid(result);
    const hits: string[] = [];
    for (const e of result.edges) {
      for (const seg of parseSegments(e.d)) {
        for (const box of boxes.values()) {
          if (box.uid === e.parentCheckUid || box.uid === e.childCheckUid) continue;
          if (segmentHitsRect(seg, box)) {
            hits.push(`${e.uid} -> ${box.uid}`);
          }
        }
      }
    }
    return hits;
  }

  it(
    "routes every edge of the service graph around node boxes " +
      "(positive control for the pre-fix defect)",
    () => {
      // This is the graph that failed before the dummy-vertex fix: db→web
      // spans layers 0→2 and its midX landed inside layer 1's column, drawing
      // the path through api's box — the sweep reported 3 intersections
      // (one per segment). A future refactor that quietly reintroduces
      // straight-through routing will fail this exact assertion again.
      const nodes = [node("db"), node("cache"), node("queue"), node("api"), node("web"), node("workers"), node("report")];
      const edges = [
        edge("db", "api"),
        edge("cache", "api", "soft"),
        edge("api", "web"),
        edge("queue", "workers"),
        edge("db", "queue"),
        edge("db", "web", "soft"),
        edge("db", "report"),
        edge("cache", "report", "soft"),
      ];
      const result = layoutDependencyTree(nodes, edges);
      expect(edgeNodeIntersections(result)).toEqual([]);
      // Edge bookkeeping is unchanged: one path per seeded edge.
      expect(result.edges).toHaveLength(8);
      const byUid = new Map(result.edges.map((e) => [e.uid, e]));
      for (const e of edges) expect(byUid.get(e.uid)?.d).toBeTruthy();
    },
  );

  it("sweep helper really can fail — a hand-built path through a box is detected", () => {
    // Guards against a vacuous sweep: if the router ever regresses to the
    // pre-fix straight-through shape, the helper must report >0.
    const box = { uid: "u-api", x: 24 + 180 + 220, y: 24, width: 180, height: 56 };
    const fake: Parameters<typeof edgeNodeIntersections>[0] = {
      edges: [
        {
          uid: "e-db>web",
          parentCheckUid: "u-db",
          childCheckUid: "u-web",
          kind: "soft",
          // Pre-fix shape: midX inside layer 1's column, horizontal at the
          // parent's centre y and a vertical riser straight through api.
          d: `M 204 52 H ${box.x + 90} V 300 H 604`,
        },
      ],
      nodes: [box as LayoutBox],
    } as unknown as ReturnType<typeof layoutDependencyTree>;
    expect(edgeNodeIntersections(fake)).toEqual(["e-db>web -> u-api"]);
  });

  it("keeps chains with 2- and 3-layer spans clear of every node box", () => {
    const nodes = [node("A"), node("B"), node("C"), node("D"), node("E")];
    const edges = [edge("A", "C"), edge("C", "E"), edge("A", "E")];
    const result = layoutDependencyTree(nodes, edges);
    expect(edgeNodeIntersections(result)).toEqual([]);
    // A→E spans 2 layers (E sits at layer 2 via C): one dummy in layer 1,
    // so the path has one H per gap crossing plus the final H into the
    // child = 3 horizontal runs.
    const long = result.edges.find((e) => e.uid === "e-A>E");
    expect(long?.d.split("H").length).toBe(1 + 2 + 1);
  });

  it("keeps a diamond with a long edge clear of every node box", () => {
    const nodes = [node("A"), node("B"), node("C"), node("D")];
    const edges = [edge("A", "B"), edge("A", "C"), edge("B", "D"), edge("C", "D"), edge("A", "D")];
    const result = layoutDependencyTree(nodes, edges);
    expect(edgeNodeIntersections(result)).toEqual([]);
  });

  it("keeps the 200-node generated graph with 2-layer shortcuts clear", () => {
    const nodes: LayoutInputNode[] = [];
    const edges: LayoutInputEdge[] = [];
    for (let l = 0; l < 10; l++) {
      for (let i = 0; i < 20; i++) {
        nodes.push(node(`L${l}N${String(i).padStart(2, "0")}`));
      }
    }
    for (let l = 0; l < 9; l++) {
      for (let i = 0; i < 20; i++) {
        edges.push(edge(`L${l}N${String(i).padStart(2, "0")}`, `L${l + 1}N${String((i + l) % 20).padStart(2, "0")}`));
        if (i % 5 === 0 && l < 8) {
          edges.push(edge(`L${l}N${String(i).padStart(2, "0")}`, `L${l + 2}N${String((i * 3 + l) % 20).padStart(2, "0")}`));
        }
      }
    }
    const result = layoutDependencyTree(nodes, edges);
    expect(result.nodes).toHaveLength(200);
    expect(boxesAreDisjoint(result.nodes)).toBe(true);
    expect(edgeNodeIntersections(result)).toEqual([]);
  });

  it("never leaks dummy ids into layers and keeps every real node exactly once", () => {
    const nodes = [node("A"), node("B"), node("C"), node("D")];
    const edges = [edge("A", "D"), edge("A", "B"), edge("B", "D")];
    const result = layoutDependencyTree(nodes, edges);
    const flat = result.layers.flat();
    expect(new Set(flat).size).toBe(flat.length);
    expect(flat.sort()).toEqual(nodes.map((n) => n.uid).sort());
    for (const layer of result.layers) {
      for (const uid of layer) expect(uid.startsWith("\u0000")).toBe(false);
    }
    expect(result.edges).toHaveLength(3);
    // Dummy points stay inside the reported bounds.
    const maxNodeBottom = Math.max(...result.nodes.map((b) => b.y + b.height));
    expect(result.bounds.maxY).toBeGreaterThanOrEqual(maxNodeBottom);
  });

  it("is deterministic under shuffled input when dummies are present", () => {
    const nodes = [node("A"), node("B"), node("C"), node("D"), node("E")];
    const edges = [edge("A", "E"), edge("A", "C"), edge("C", "E"), edge("B", "E")];
    const a = layoutDependencyTree(nodes, edges);
    const b = layoutDependencyTree([...nodes].reverse(), [...edges].reverse());
    expect(boxByUid(a)).toEqual(boxByUid(b));
    expect(a.edges.map((e) => [e.uid, e.d])).toEqual(b.edges.map((e) => [e.uid, e.d]));
    expect(a.layers).toEqual(b.layers);
  });
});

describe("rootsOf", () => {
  it("returns one root per component in a disconnected graph", () => {
    const nodes = [node("A"), node("B"), node("X"), node("Y"), node("Z")];
    const edges = [edge("A", "B"), edge("X", "Y"), edge("X", "Z")];
    expect(rootsOf(nodes, edges)).toEqual(["u-A", "u-X"]);
  });

  it("ignores orphan edges when deciding roots", () => {
    const nodes = [node("A")];
    const edges = [edge("ghost", "A")];
    expect(rootsOf(nodes, edges)).toEqual(["u-A"]);
  });
});

describe("collapseToDepth", () => {
  const chain = [node("A"), node("B"), node("C"), node("D"), node("E")];
  const chainEdges = [edge("A", "B"), edge("B", "C"), edge("C", "D"), edge("D", "E")];

  it("depth 0 keeps roots only and counts dropped children", () => {
    const result = collapseToDepth(chain, chainEdges, 0);
    expect(result.nodes.map((n) => n.uid)).toEqual(["u-A"]);
    expect(result.edges).toEqual([]);
    expect(result.hiddenByNode.get("u-A")).toBe(1);
    expect(result.hiddenByNode.size).toBe(1);
  });

  it("depth 3 on a 5-node chain hides the deepest node with a correct count", () => {
    const result = collapseToDepth(chain, chainEdges, 3);
    expect(result.nodes.map((n) => n.uid)).toEqual(["u-A", "u-B", "u-C", "u-D"]);
    expect(result.edges).toHaveLength(3);
    expect(result.hiddenByNode.get("u-D")).toBe(1);
    expect(result.hiddenByNode.has("u-C")).toBe(false);
  });

  it("counts all dropped direct children of a root", () => {
    const nodes = [node("R"), node("c1"), node("c2"), node("c3")];
    const edges = [edge("R", "c1"), edge("R", "c2"), edge("R", "c3")];
    const result = collapseToDepth(nodes, edges, 0);
    expect(result.hiddenByNode.get("u-R")).toBe(3);
  });

  it("keeps everything and reports nothing hidden beyond the last level", () => {
    const result = collapseToDepth(chain, chainEdges, 10);
    expect(result.nodes).toHaveLength(5);
    expect(result.edges).toHaveLength(4);
    expect(result.hiddenByNode.size).toBe(0);
  });
});

describe("layoutDependencyTree — dummy vertices stay cheap", () => {
  // A dummy only needs a band for a horizontal run. When it took a full node
  // row (88px) a long edge doubled the canvas height and pushed real nodes
  // down — measured on a 7-node demo graph with two multi-layer edges.
  it("a multi-layer edge grows a layer by a band, not by a whole node row", () => {
    const nodes = [node("a"), node("b"), node("c")];
    const adjacent = layoutDependencyTree(nodes, [
      edge("a", "b"),
      edge("b", "c"),
    ]);
    // Same nodes, plus a long edge that needs one dummy in layer 1.
    const long = layoutDependencyTree(nodes, [
      edge("a", "b"),
      edge("b", "c"),
      edge("a", "c"),
    ]);

    expect(long.height).toBeGreaterThan(adjacent.height); // the dummy exists
    // One dummy row, not one node row: the pre-fix pitch was nodeHeight+nodeGap.
    expect(long.height - adjacent.height).toBeLessThan(56 + 32);
  });

  it("keeps real nodes in the same order when a long edge joins the graph", () => {
    const nodes = [node("a"), node("b"), node("c")];
    const before = layoutDependencyTree(nodes, [edge("a", "b"), edge("b", "c")]);
    const after = layoutDependencyTree(nodes, [
      edge("a", "b"),
      edge("b", "c"),
      edge("a", "c"),
    ]);

    // Layer membership must not change; only y positions may shift slightly.
    expect(after.layers).toEqual(before.layers);
    for (const layer of after.layers) {
      expect(layer.every((uid) => !uid.startsWith("\u0000"))).toBe(true);
    }
  });
});
