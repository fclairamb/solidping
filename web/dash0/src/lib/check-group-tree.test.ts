import { describe, expect, it } from "vitest";

import {
  allowedParents,
  flattenGroupTree,
  groupAncestors,
  groupDescendants,
  groupHeight,
  groupPath,
} from "@/lib/check-group-tree";

// platform > payments > card ; platform > search ; billing (top level)
const groups = [
  { uid: "card", name: "Card API", sortOrder: 0, parentUid: "payments" },
  { uid: "billing", name: "Billing", sortOrder: 2 },
  { uid: "search", name: "Search", sortOrder: 1, parentUid: "platform" },
  { uid: "platform", name: "Platform", sortOrder: 1 },
  { uid: "payments", name: "Payments", sortOrder: 0, parentUid: "platform" },
];

describe("flattenGroupTree", () => {
  it("lists each parent before its sub-groups, siblings by sortOrder", () => {
    expect(flattenGroupTree(groups).map(({ group, depth }) => `${depth}:${group.uid}`)).toEqual([
      "0:platform",
      "1:payments",
      "2:card",
      "1:search",
      "0:billing",
    ]);
  });

  it("shows a group whose parent is unknown at the top level", () => {
    const orphan = [{ uid: "a", name: "A", sortOrder: 0, parentUid: "gone" }];
    expect(flattenGroupTree(orphan)).toEqual([{ group: orphan[0], depth: 0 }]);
  });

  it("survives a cycle", () => {
    const cycle = [
      { uid: "a", name: "A", sortOrder: 0, parentUid: "b" },
      { uid: "b", name: "B", sortOrder: 0, parentUid: "a" },
    ];
    expect(flattenGroupTree(cycle).map(({ group }) => group.uid).sort()).toEqual(["a", "b"]);
  });
});

describe("paths and subtrees", () => {
  it("names the ancestors nearest first", () => {
    expect(groupAncestors(groups, "card").map((g) => g.uid)).toEqual(["payments", "platform"]);
  });

  it("builds the path label", () => {
    expect(groupPath(groups, "card")).toBe("Platform / Payments / Card API");
    expect(groupPath(groups, "billing")).toBe("Billing");
  });

  it("collects descendants and height", () => {
    expect([...groupDescendants(groups, "platform")].sort()).toEqual(["card", "payments", "search"]);
    expect(groupHeight(groups, "platform")).toBe(3);
    expect(groupHeight(groups, "billing")).toBe(1);
  });
});

describe("allowedParents", () => {
  it("offers only the first two levels for a new group", () => {
    expect(allowedParents(groups).map((g) => g.uid).sort()).toEqual([
      "billing",
      "payments",
      "platform",
      "search",
    ]);
  });

  it("excludes the group itself, its sub-groups and too-deep parents", () => {
    // payments > card is two levels: search (level two) would make it four.
    expect(allowedParents(groups, "payments").map((g) => g.uid).sort()).toEqual([
      "billing",
      "platform",
    ]);
    // A leaf can go under any first- or second-level group but itself.
    expect(allowedParents(groups, "card").map((g) => g.uid).sort()).toEqual([
      "billing",
      "payments",
      "platform",
      "search",
    ]);
  });

  it("keeps a moved subtree within three levels", () => {
    // platform is three levels tall: it can only stay at the top level.
    expect(allowedParents(groups, "platform")).toEqual([]);
  });
});
