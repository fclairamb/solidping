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
