// Nested check groups (spec 2026-12-08-02): helpers that turn the flat group
// list the API returns (each group carrying an optional parentUid) into the
// tree the dashboard renders. Groups nest up to MAX_CHECK_GROUP_DEPTH levels;
// the server enforces it, these helpers only keep the UI from offering moves
// it would refuse.

/** Same limit as models.MaxCheckGroupDepth on the server. */
export const MAX_CHECK_GROUP_DEPTH = 3;

export interface TreeGroupLike {
  uid: string;
  name: string;
  sortOrder: number;
  parentUid?: string | null;
}

/** The parent uid a group hangs under, "" for a root (or an unknown parent). */
function parentKey<G extends TreeGroupLike>(group: G, byUid: Map<string, G>): string {
  const parent = group.parentUid ?? "";
  return parent && byUid.has(parent) && parent !== group.uid ? parent : "";
}

/**
 * Children of every group, keyed by parent uid ("" for the top level), each
 * list in sortOrder then name order. A group whose parent is missing from the
 * list (deleted, or not visible) is shown at the top level rather than lost.
 */
export function groupChildren<G extends TreeGroupLike>(groups: readonly G[]): Map<string, G[]> {
  const byUid = new Map(groups.map((g) => [g.uid, g]));
  const children = new Map<string, G[]>();
  for (const group of groups) {
    const key = parentKey(group, byUid);
    const list = children.get(key);
    if (list) list.push(group);
    else children.set(key, [group]);
  }
  for (const list of children.values()) {
    list.sort((a, b) => a.sortOrder - b.sortOrder || a.name.localeCompare(b.name));
  }
  return children;
}

export interface FlatTreeEntry<G> {
  group: G;
  /** 0 for a top-level group. */
  depth: number;
}

/** Every group, depth first: each parent followed by its sub-groups. */
export function flattenGroupTree<G extends TreeGroupLike>(groups: readonly G[]): FlatTreeEntry<G>[] {
  const children = groupChildren(groups);
  const out: FlatTreeEntry<G>[] = [];
  const seen = new Set<string>();
  const walk = (parent: string, depth: number) => {
    for (const group of children.get(parent) ?? []) {
      if (seen.has(group.uid)) continue;
      seen.add(group.uid);
      out.push({ group, depth });
      walk(group.uid, depth + 1);
    }
  };
  walk("", 0);
  // A cycle (never written by the server, but cheap to survive) leaves its
  // groups unreached: show them at the top level.
  for (const group of groups) {
    if (!seen.has(group.uid)) {
      seen.add(group.uid);
      out.push({ group, depth: 0 });
    }
  }
  return out;
}

/** Ancestors of a group, nearest first. */
export function groupAncestors<G extends TreeGroupLike>(groups: readonly G[], uid: string): G[] {
  const byUid = new Map(groups.map((g) => [g.uid, g]));
  const out: G[] = [];
  const seen = new Set<string>([uid]);
  let current = byUid.get(uid);
  while (current) {
    const parentUid = current.parentUid;
    if (!parentUid || seen.has(parentUid)) break;
    const parent = byUid.get(parentUid);
    if (!parent) break;
    seen.add(parentUid);
    out.push(parent);
    current = parent;
  }
  return out;
}

/** "Platform / Payments / Card API": the group's name after its ancestors'. */
export function groupPath<G extends TreeGroupLike>(groups: readonly G[], uid: string): string {
  const group = groups.find((g) => g.uid === uid);
  if (!group) return "";
  return [...groupAncestors(groups, uid).reverse(), group].map((g) => g.name).join(" / ");
}

/** The uids of a group's sub-groups, at any depth (the group excluded). */
export function groupDescendants<G extends TreeGroupLike>(groups: readonly G[], uid: string): Set<string> {
  const children = groupChildren(groups);
  const out = new Set<string>();
  const walk = (parent: string) => {
    for (const child of children.get(parent) ?? []) {
      if (out.has(child.uid) || child.uid === uid) continue;
      out.add(child.uid);
      walk(child.uid);
    }
  };
  walk(uid);
  return out;
}

/** Levels in a group's subtree: 1 for a group without sub-groups. */
export function groupHeight<G extends TreeGroupLike>(groups: readonly G[], uid: string): number {
  const children = groupChildren(groups);
  const seen = new Set<string>();
  const height = (parent: string): number => {
    if (seen.has(parent)) return 0;
    seen.add(parent);
    let max = 0;
    for (const child of children.get(parent) ?? []) max = Math.max(max, height(child.uid));
    return max + 1;
  };
  return height(uid);
}

/**
 * The groups a group may be moved under (or a new group created under, when
 * `uid` is undefined): not itself, not one of its sub-groups, and not so deep
 * that the moved subtree would exceed MAX_CHECK_GROUP_DEPTH levels.
 */
export function allowedParents<G extends TreeGroupLike>(groups: readonly G[], uid?: string): G[] {
  const excluded = uid ? groupDescendants(groups, uid) : new Set<string>();
  if (uid) excluded.add(uid);
  const height = uid ? groupHeight(groups, uid) : 1;
  return groups.filter((g) => {
    if (excluded.has(g.uid)) return false;
    const parentDepth = groupAncestors(groups, g.uid).length + 1;
    return parentDepth + height <= MAX_CHECK_GROUP_DEPTH;
  });
}
