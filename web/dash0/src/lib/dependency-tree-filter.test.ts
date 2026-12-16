import { describe, expect, it } from "vitest";

import type { GraphEdge, GraphNode } from "@/api/hooks";
import { filterDependencyGraph, resolveGroupFilter } from "@/lib/dependency-tree-filter";

const groups = Array.from({ length: 15 }, (_, i) => ({
  uid: `g${i}`,
  slug: `group-${i}`,
  name: `Group ${i}`,
  sortOrder: i,
  parentUid: null as string | null,
}));
// group-1 has a sub-group (g10), which has its own sub-group (g11).
groups[10].parentUid = "g1";
groups[11].parentUid = "g10";

const node = (uid: string, extra: Partial<GraphNode> = {}): GraphNode => ({
  uid,
  slug: uid,
  name: uid.toUpperCase(),
  status: "up",
  type: "http",
  ...extra,
});

const nodes: GraphNode[] = [
  node("a", { checkGroupUid: "g1" }),
  node("b", { checkGroupUid: "g10", type: "dns", status: "down" }),
  node("c", { checkGroupUid: "g11", type: "tcp" }),
  node("d", { checkGroupUid: "g2" }),
  node("e"),
];
const edges: GraphEdge[] = [
  { uid: "e1", parentCheckUid: "a", childCheckUid: "b", kind: "hard" },
  { uid: "e2", parentCheckUid: "b", childCheckUid: "c", kind: "soft" },
  { uid: "e3", parentCheckUid: "d", childCheckUid: "e", kind: "hard" },
];
const none = { statuses: new Set<string>(), types: new Set<string>() };
const uids = (r: { nodes: GraphNode[] }) => r.nodes.map((n) => n.uid);

describe("resolveGroupFilter", () => {
  it("selects a group by slug with all its sub-groups", () => {
    expect(resolveGroupFilter(groups, "group-1")).toEqual(new Set(["g1", "g10", "g11"]));
  });

  it("still accepts a group uid", () => {
    expect(resolveGroupFilter(groups, "g2")).toEqual(new Set(["g2"]));
  });

  it("matches nothing for an unknown group, and passes none through", () => {
    expect(resolveGroupFilter(groups, "missing")).toEqual(new Set());
    expect(resolveGroupFilter(groups, "none")).toBe("none");
    expect(resolveGroupFilter(groups, undefined)).toBeUndefined();
  });
});

describe("filterDependencyGraph", () => {
  it("keeps a group's sub-group checks, like the checks list", () => {
    const r = filterDependencyGraph(
      { nodes, edges },
      { ...none, groupUids: resolveGroupFilter(groups, "group-1") },
    );
    expect(uids(r)).toEqual(["a", "b", "c"]);
    expect(r.edges.map((e) => e.uid)).toEqual(["e1", "e2"]);
  });

  it("filters ungrouped checks with none", () => {
    expect(uids(filterDependencyGraph({ nodes, edges }, { ...none, groupUids: "none" }))).toEqual(["e"]);
  });

  it("accepts several types and statuses at once", () => {
    expect(
      uids(filterDependencyGraph({ nodes, edges }, { ...none, types: new Set(["dns", "tcp"]) })),
    ).toEqual(["b", "c"]);
    expect(
      uids(filterDependencyGraph({ nodes, edges }, { ...none, statuses: new Set(["down"]) })),
    ).toEqual(["b"]);
  });

  it("filters edges by kind and search by name", () => {
    const r = filterDependencyGraph({ nodes, edges }, { ...none, kind: "soft", q: "b" });
    expect(uids(r)).toEqual(["b"]);
    expect(filterDependencyGraph({ nodes, edges }, { ...none, kind: "soft" }).edges.map((e) => e.uid)).toEqual([
      "e2",
    ]);
  });
});
