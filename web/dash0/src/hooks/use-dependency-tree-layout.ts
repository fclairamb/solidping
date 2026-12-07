import { useEffect, useState } from "react";

import {
  layoutDependencyTree,
  type LayoutInputEdge,
  type LayoutInputNode,
  type LayoutOptions,
  type LayoutResult,
} from "@/lib/dependency-tree-layout";

const NO_OPTIONS: LayoutOptions = {};

/**
 * Structural identity of a layout request. The page rebuilds its node/edge
 * arrays on every render, so depending on array identity would re-layout
 * forever; what actually changes the picture is which nodes and edges are in
 * it (and the card size). Names are deliberately left out: they only affect
 * labels, which the canvas reads straight off the node data.
 */
function layoutKey(
  nodes: LayoutInputNode[],
  edges: LayoutInputEdge[],
  opts: LayoutOptions,
): string {
  const nodeIds = nodes.map((n) => n.uid).sort();
  const edgeIds = edges.map((e) => e.uid).sort();
  return [
    nodeIds.join(","),
    edgeIds.join(","),
    opts.nodeWidth ?? "",
    opts.nodeHeight ?? "",
    opts.rankGap ?? "",
    opts.nodeGap ?? "",
  ].join("|");
}

/**
 * useDependencyTreeLayout runs the ELK-backed layout off the render path.
 *
 * ELK is asynchronous, so the first render of a graph has no geometry. The
 * hook keeps the last finished result and reports `pending` while a new one is
 * computed: filters and focus change the input on every click, and blanking
 * the canvas between passes would read as a flicker.
 */
export function useDependencyTreeLayout(
  nodes: LayoutInputNode[],
  edges: LayoutInputEdge[],
  opts: LayoutOptions = NO_OPTIONS,
): { layout: LayoutResult | null; pending: boolean; error: Error | null } {
  const key = layoutKey(nodes, edges, opts);
  const [settled, setSettled] = useState<{ key: string; layout: LayoutResult } | null>(null);
  const [error, setError] = useState<Error | null>(null);

  useEffect(() => {
    // Already have the geometry for exactly this input.
    if (settled?.key === key) return undefined;
    let cancelled = false;
    layoutDependencyTree(nodes, edges, opts)
      .then((result) => {
        if (cancelled) return;
        setSettled({ key, layout: result });
        setError(null);
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setError(err instanceof Error ? err : new Error(String(err)));
      });
    return () => {
      cancelled = true;
    };
  }, [key, nodes, edges, opts, settled?.key]);

  return { layout: settled?.layout ?? null, pending: settled?.key !== key, error };
}
