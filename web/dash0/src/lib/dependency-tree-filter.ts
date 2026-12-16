// Filtering of the org dependency graph (dependency tree page), kept apart
// from the route so the rules can be unit-tested. They mirror the checks
// list (routes/orgs/$org/checks.index.tsx): status and type are multi-select,
// and the group filter takes a group slug (or "none" for ungrouped checks)
// and keeps the checks of that group and of all its sub-groups, like the
// server-side `checkGroupUid` filter of GET /checks.

import type { GraphEdge, GraphNode } from "@/api/hooks";
import { groupDescendants, type TreeGroupLike } from "@/lib/check-group-tree";

export type EdgeKindFilter = "hard" | "soft" | "all";

export interface DependencyGraphFilter {
  /** Status tokens to keep; empty keeps every status. */
  statuses: ReadonlySet<string>;
  /** Check types to keep; empty keeps every type. */
  types: ReadonlySet<string>;
  /**
   * Group uids to keep, "none" for ungrouped checks only, undefined for no
   * group filter. An empty set matches nothing (an unknown group).
   */
  groupUids?: ReadonlySet<string> | "none";
  kind?: EdgeKindFilter;
  /** Free-text search on name and slug, case-insensitive. */
  q?: string;
}

interface GroupLike extends TreeGroupLike {
  slug: string;
}

/**
 * The uids a `?group=` value selects: the group and its sub-groups at any
 * depth. The value is a slug, as on the checks list; a uid is accepted too so
 * links written before the slug switch keep working. "none" is passed
 * through; an unknown value (or groups not loaded yet) gives an empty set,
 * which shows nothing rather than the whole graph.
 */
export function resolveGroupFilter<G extends GroupLike>(
  groups: readonly G[] | undefined,
  value: string | undefined,
): ReadonlySet<string> | "none" | undefined {
  if (!value) return undefined;
  if (value === "none") return "none";
  const group = (groups ?? []).find((g) => g.slug === value || g.uid === value);
  if (!group) return new Set();
  return new Set([group.uid, ...groupDescendants(groups ?? [], group.uid)]);
}

export function filterDependencyGraph(
  graph: { nodes: GraphNode[]; edges: GraphEdge[] },
  filter: DependencyGraphFilter,
): { nodes: GraphNode[]; edges: GraphEdge[] } {
  const q = (filter.q ?? "").toLowerCase();
  const { groupUids } = filter;
  const nodes = graph.nodes.filter((n) => {
    if (filter.statuses.size > 0 && !filter.statuses.has(n.status ?? "unknown")) return false;
    if (filter.types.size > 0 && !(n.type && filter.types.has(n.type))) return false;
    if (groupUids === "none") {
      if (n.checkGroupUid) return false;
    } else if (groupUids && !(n.checkGroupUid && groupUids.has(n.checkGroupUid))) {
      return false;
    }
    if (q && !`${n.name} ${n.slug}`.toLowerCase().includes(q)) return false;
    return true;
  });
  const uids = new Set(nodes.map((n) => n.uid));
  const edges = graph.edges.filter(
    (e) =>
      uids.has(e.parentCheckUid) &&
      uids.has(e.childCheckUid) &&
      (!filter.kind || filter.kind === "all" || e.kind === filter.kind),
  );
  return { nodes, edges };
}
