import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import type { GraphNode, GraphResponse } from "@/api/hooks";
import { cn } from "@/lib/utils";
import { rootsOf } from "@/lib/dependency-tree-layout";

// Grouped, indented tree table for the dependency tree page (spec
// specs/done/2026/12/2026-12-06-01-dependency-tree.md §"Accessibility" and §"Mobile"):
// roots → descendants, one row per visible node. Doubles as the screen-reader
// fallback (sr-only above `md`) and the mobile view (the SVG canvas is hidden
// below `md`), so it is a first-class surface, not dead code. Tap/click a row
// to select the node.

type DependencyTreeFallbackProps = {
  graph: GraphResponse;
  /** The visible (filtered) node set — rows outside it are not rendered. */
  visibleUids: Set<string>;
  selectedUid?: string;
  hiddenByNode: Map<string, number>;
  onSelectNode: (uid: string | null) => void;
  /** Check group uid → display name. */
  groupNames?: ReadonlyMap<string, string>;
};

// Same glyph contract as the SVG canvas (§"Health semantics") — text, not
// colour, so the table works without any CSS at all.
const STATUS_GLYPH: Record<string, string> = {
  up: "✓",
  down: "!",
  warning: "!",
  degraded: "!",
  stale: "–",
  validating: "…",
  created: "…",
  unknown: "?",
};

const STATUS_CLASS: Record<string, string> = {
  up: "text-status-ok",
  down: "text-status-error",
  warning: "text-status-warning-foreground",
  degraded: "text-status-warning-foreground",
  stale: "text-muted-foreground",
  validating: "text-muted-foreground",
  created: "text-muted-foreground",
  unknown: "text-muted-foreground",
};

export function DependencyTreeFallback({
  graph,
  visibleUids,
  selectedUid,
  hiddenByNode,
  onSelectNode,
  groupNames,
}: DependencyTreeFallbackProps) {
  const { t } = useTranslation("dependencyTree");

  // Rows in tree order: each root starts a group, then depth-first over its
  // children (sorted by name) so the indentation mirrors the graph's flow.
  // Multiple parents show a node under each parent — the topology is a DAG,
  // not a tree (spec "Scope"), so a repeated row is honest, not a bug.
  const rows = useMemo(() => {
    const nodeByUid = new Map(
      graph.nodes.filter((n) => visibleUids.has(n.uid)).map((n) => [n.uid, n]),
    );
    const childrenOf = new Map<string, string[]>();
    for (const e of graph.edges) {
      if (!nodeByUid.has(e.parentCheckUid) || !nodeByUid.has(e.childCheckUid)) continue;
      const list = childrenOf.get(e.parentCheckUid);
      if (list) {
        if (!list.includes(e.childCheckUid)) list.push(e.childCheckUid);
      } else {
        childrenOf.set(e.parentCheckUid, [e.childCheckUid]);
      }
    }
    for (const list of childrenOf.values()) {
      list.sort((a, b) => {
        const na = nodeByUid.get(a);
        const nb = nodeByUid.get(b);
        return (na?.name ?? a) < (nb?.name ?? b) ? -1 : 1;
      });
    }
    const out: { node: GraphNode; depth: number }[] = [];
    const visit = (uid: string, depth: number, seen: Set<string>) => {
      const node = nodeByUid.get(uid);
      if (!node) return;
      out.push({ node, depth });
      // `seen` guards the diamond case (A→B, A→C, B→D, C→D): D renders once
      // per parent path but never cycles back onto itself.
      if (seen.has(uid)) return;
      const next = new Set(seen);
      next.add(uid);
      for (const child of childrenOf.get(uid) ?? []) visit(child, depth + 1, next);
    };
    const roots = rootsOf([...nodeByUid.values()], graph.edges).filter((uid) =>
      nodeByUid.has(uid),
    );
    for (const root of roots) visit(root, 0, new Set());
    // Orphans of the visible set (their parent was filtered out) still get a
    // row, otherwise a filter could silently hide a node the table promised.
    const placed = new Set(out.map((r) => r.node.uid));
    for (const node of nodeByUid.values()) {
      if (!placed.has(node.uid)) out.push({ node, depth: 0 });
    }
    return out;
  }, [graph, visibleUids]);

  return (
    <div
      className={cn(
        // sr-only above md: the SVG canvas is the visual surface there, but
        // the table stays in the a11y tree as the non-SVG fallback.
        "rounded-xl border bg-card shadow-card md:sr-only",
      )}
      role="region"
      aria-label={t("a11y.tableLabel")}
    >
      <table className="w-full border-collapse text-sm">
        <thead>
          <tr className="border-b bg-muted/50 text-left text-xs text-muted-foreground">
            <th className="px-3 py-3 font-medium">{t("a11y.statusColumn")}</th>
            <th className="px-3 py-3 font-medium">{t("a11y.nameColumn")}</th>
            <th className="hidden px-3 py-3 font-medium sm:table-cell">
              {t("a11y.typeColumn")}
            </th>
            <th className="hidden px-3 py-3 font-medium md:table-cell">
              {t("a11y.groupColumn")}
            </th>
          </tr>
        </thead>
        <tbody>
          {rows.map(({ node, depth }) => {
            const status = node.status ?? "unknown";
            const hidden = hiddenByNode.get(node.uid) ?? 0;
            return (
              <tr
                key={`${depth}-${node.uid}`}
                className={cn(
                  "border-b last:border-b-0",
                  selectedUid === node.uid && "bg-accent",
                )}
              >
                <td className="px-3 py-2">
                  <span className="flex min-h-[40px] items-center gap-2">
                    <span
                      aria-hidden="true"
                      className={cn(
                        "inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-full border text-xs font-bold",
                        STATUS_CLASS[status] ?? STATUS_CLASS.unknown,
                      )}
                    >
                      {STATUS_GLYPH[status] ?? STATUS_GLYPH.unknown}
                    </span>
                    <span className="sr-only">{t(`status.${status}`)}</span>
                  </span>
                </td>
                <td className="px-3 py-2">
                  {/* Row acts as the touch target (≥40px tall) and selects
                      the node — same callback the SVG uses. */}
                  <button
                    type="button"
                    onClick={() => onSelectNode(selectedUid === node.uid ? null : node.uid)}
                    className="flex min-h-[40px] w-full items-center gap-2 rounded-md text-left"
                    data-testid={`dependency-tree-row-${node.uid}`}
                    aria-pressed={selectedUid === node.uid}
                  >
                    <span
                      className="text-foreground"
                      style={{ paddingInlineStart: `${depth * 16}px` }}
                    >
                      {node.name || node.slug}
                      {hidden > 0 && (
                        <span className="ml-2 text-xs text-muted-foreground">
                          {t("hiddenCount", { count: hidden })}
                        </span>
                      )}
                    </span>
                  </button>
                </td>
                <td className="hidden px-3 py-2 text-muted-foreground sm:table-cell">
                  {node.type}
                </td>
                <td className="hidden px-3 py-2 text-muted-foreground md:table-cell">
                  {node.checkGroupUid
                    ? (groupNames?.get(node.checkGroupUid) ?? node.checkGroupUid)
                    : null}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
