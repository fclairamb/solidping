import { useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { AlertTriangle, Copy, LocateFixed, Maximize2, Network, RefreshCw, Search, Unlink, X } from "lucide-react";
import { toast } from "sonner";
import { useDependencyTreeLayout } from "@/hooks/use-dependency-tree-layout";
import {
  fetchDependencyGraphMermaid,
  useCheckGroups,
  useCheckTypes,
  useDependencyGraph,
} from "@/api/hooks";
import { translatedCheckTypeLabel } from "@/components/shared/check-type-identity";
import {
  filterDependencyGraph,
  resolveGroupFilter,
  type EdgeKindFilter,
} from "@/lib/dependency-tree-filter";
import {
  DependencyTreeCanvas,
} from "@/components/dependencies/dependency-tree-canvas";
import {
  DependencyTreeFallback,
} from "@/components/dependencies/dependency-tree-fallback";
import {
  DependencyTreePanel,
} from "@/components/dependencies/dependency-tree-panel";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { FacetedFilter } from "@/components/shared/faceted-filter";
import {
  parseFacetedFilterParam,
  serializeFacetedFilterParam,
} from "@/lib/faceted-filter";
import { Input } from "@/components/ui/input";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { SegmentedControl } from "@/components/ui/segmented-control";
import { Skeleton } from "@/components/ui/skeleton";
import { useDebounce } from "@/lib/use-debounce";
import { useMediaQuery } from "@/hooks/use-media-query";
import { cn } from "@/lib/utils";
import { QueryErrorView } from "@/components/shared/error-views";
import { PageHeader } from "@/components/shared/page-header";
import { useLiveSubscription } from "@/contexts/LiveEventsContext";
import {
  collapseToDepth,
  focusNeighborhood,
} from "@/lib/dependency-tree-layout";

// Dependency tree page (spec specs/done/2026/12/2026-12-06-01-dependency-tree.md,
// steps 4-5). Read-only, org-wide, health-overlaid. Editing stays on the
// per-check edit route; this page never mutates.

// §"Additive JSON contract": the server's status vocabulary. Anything else in
// the payload renders as "unknown" rather than crashing the mapping.
const STATUSES = [
  "up",
  "down",
  "warning",
  "degraded",
  "stale",
  "validating",
  "created",
  "unknown",
] as const;

// Search params are URL state, not useState (same pattern as events.tsx):
// bookmarkable, deep-linkable, survives a refresh. validateSearch normalizes
// unknown values away instead of letting a hand-edited URL filter to nothing.
interface DependencyTreeSearch {
  sel?: string;
  focus?: string;
  depth?: number;
  status?: string;
  /** Check types, comma-separated (multi-select, as on the checks list). */
  type?: string;
  /** A check-group slug (its sub-groups included), or "none" for ungrouped
   * checks: the same `?group=` as the checks list. */
  group?: string;
  kind?: EdgeKindFilter;
  q?: string;
  disconnected?: "1";
}

const parseStatuses = (value: unknown): string | undefined => {
  if (typeof value !== "string") return undefined;
  const kept = value
    .split(",")
    .filter((s) => (STATUSES as readonly string[]).includes(s));
  return kept.length > 0 ? kept.join(",") : undefined;
};

const parseEdgeKind = (value: unknown): EdgeKindFilter | undefined =>
  value === "hard" || value === "soft" || value === "all" ? value : undefined;

const parseShortString = (value: unknown): string | undefined =>
  typeof value === "string" && value.length > 0 && value.length <= 200
    ? value
    : undefined;

export const Route = createFileRoute("/orgs/$org/dependency-tree")({
  component: DependencyTreePage,
  validateSearch: (search: Record<string, unknown>): DependencyTreeSearch => {
    const out: DependencyTreeSearch = {};
    if (typeof search.sel === "string" && search.sel) out.sel = search.sel;
    if (typeof search.focus === "string" && search.focus) out.focus = search.focus;
    // Depth 1-10: 0 would show roots only without saying so, anything larger
    // is indistinguishable from "all" on real graphs.
    if (typeof search.depth === "number" && Number.isFinite(search.depth)) {
      out.depth = Math.min(10, Math.max(1, Math.round(search.depth)));
    }
    const status = parseStatuses(search.status);
    if (status) out.status = status;
    const type = parseShortString(search.type);
    if (type) out.type = type;
    const group = parseShortString(search.group);
    if (group) out.group = group;
    const kind = parseEdgeKind(search.kind);
    if (kind && kind !== "all") out.kind = kind;
    const q = parseShortString(search.q);
    if (q) out.q = q;
    if (search.disconnected === "1") out.disconnected = "1";
    return out;
  },
});

const CONFIRM_ABOVE = 150;
const REFUSE_ABOVE = 500;

function DependencyTreePage() {
  const { t } = useTranslation("dependencyTree");
  const { org } = Route.useParams();
  const search = Route.useSearch();
  const navigate = useNavigate({ from: Route.fullPath });

  const {
    data: graph,
    isLoading,
    error,
    refetch,
    isRefetching,
  } = useDependencyGraph(org, { includeIsolated: search.disconnected === "1" });

  // The whole org graph (with the edge-less checks when they are shown), not
  // the filtered view: the export is for docs and AI agents, which want the
  // full topology.
  const copyMermaid = async () => {
    try {
      const text = await fetchDependencyGraphMermaid(org, {
        includeIsolated: search.disconnected === "1",
      });
      await navigator.clipboard.writeText(text);
      toast.success(t("actions.copyMermaidDone"));
    } catch {
      toast.error(t("actions.copyMermaidFailed"));
    }
  };

  // Live overlay (spec §"Live updates"): both entities invalidate the graph
  // query key via DEFAULT_QUERY_ROOTS — checks for status flips, incidents
  // for the open-incident rings.
  useLiveSubscription({ entity: "checks" });
  useLiveSubscription({ entity: "incidents" });

  // "Expand all" is the one piece of view state that is NOT URL state: it is
  // a transient zoom-out gesture, and re-deriving it from the URL would
  // fight the depth param. Everything else lives in the URL.
  const [expandedAll, setExpandedAll] = useState(false);
  // Nodes whose "+N hidden" the user clicked: their direct children are shown
  // on top of the depth limit. Transient for the same reason as expandedAll.
  const [expandedNodes, setExpandedNodes] = useState<ReadonlySet<string>>(() => new Set());
  const collapseAll = () => {
    setExpandedAll(false);
    setExpandedNodes(new Set());
  };

  // Free-text search mirrors `?q=` in the URL with the same debounced
  // write-back pattern as checks.index.tsx: seed once from the URL via a
  // lazy initializer, debounce locally, and only write the URL back when it
  // is actually stale. No second debounce implementation.
  const [qInput, setQInput] = useState(() => search.q ?? "");
  const debouncedQ = useDebounce(qInput, 300);
  useEffect(() => {
    const next = debouncedQ || undefined;
    if (next === search.q) return;
    navigate({ to: ".", search: (prev) => ({ ...prev, q: next }), replace: true });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [debouncedQ, search.q]);

  // Spec §"Mobile": the panel is a bottom sheet on phones and a right sheet
  // from md up. The canvas uses the same breakpoint for graph-vs-table.
  const isDesktop = useMediaQuery("(min-width: 768px)");
  const fitRef = useRef<(() => void) | null>(null);

  const setParam = (patch: Partial<DependencyTreeSearch>) => {
    navigate({ to: ".", search: (prev) => ({ ...prev, ...patch }), replace: true });
  };

  const clearFilters = () => {
    collapseAll();
    setQInput("");
    navigate({
      to: ".",
      search: (prev) => ({
        sel: prev.sel,
        focus: prev.focus,
        disconnected: prev.disconnected,
      }),
      replace: true,
    });
  };

  const statusSelected = useMemo(
    () =>
      parseFacetedFilterParam(search.status, new Set(STATUSES as readonly string[])),
    [search.status],
  );
  const statusFilter = useMemo(() => new Set(statusSelected), [statusSelected]);
  const typeSelected = useMemo(() => parseFacetedFilterParam(search.type), [search.type]);

  // Every group of the org, not only those the graph happens to reference:
  // the filter offers the same list as the checks page.
  const { data: checkGroups } = useCheckGroups(org);
  const groupFilter = useMemo(
    () => resolveGroupFilter(checkGroups, search.group),
    [checkGroups, search.group],
  );

  // A group filter cannot be resolved before the groups list lands: hold the
  // view back (skeleton) rather than flash "no matches" or drop the focus.
  const groupPending = !!search.group && search.group !== "none" && !checkGroups;
  const filtered = useMemo(() => {
    if (!graph || groupPending) return undefined;
    return filterDependencyGraph(graph, {
      statuses: statusFilter,
      types: new Set(typeSelected),
      groupUids: groupFilter,
      kind: search.kind,
      q: search.q,
    });
  }, [graph, groupPending, statusFilter, typeSelected, groupFilter, search.kind, search.q]);

  // Focus participates in the visible set: a focused uid that filters removed
  // is meaningless, so it clears rather than showing a graph without its pin.
  const focusActive = !!search.focus && filtered?.nodes.some((n) => n.uid === search.focus);
  useEffect(() => {
    // Only judge the focus against a loaded graph: while the query is in
    // flight (first load, or a new query key) the node set is unknown.
    if (filtered && search.focus && !focusActive) setParam({ focus: undefined });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [filtered, search.focus, focusActive]);

  // Expand/collapse applies in both views: the default one (roots + 3 levels)
  // and focus mode (2 levels each way around the focused node). "Expand all"
  // lifts the level limit; a click on a node's "+N hidden" shows that node's
  // children only.
  const visible = useMemo(() => {
    if (!filtered) return undefined;
    if (focusActive && search.focus) {
      return focusNeighborhood(
        filtered.nodes,
        filtered.edges,
        search.focus,
        expandedAll ? Number.POSITIVE_INFINITY : 2,
        expandedNodes,
      );
    }
    if (!expandedAll) {
      return collapseToDepth(filtered.nodes, filtered.edges, search.depth ?? 3, expandedNodes);
    }
    return { nodes: filtered.nodes, edges: filtered.edges, hiddenByNode: new Map<string, number>() };
  }, [filtered, focusActive, search.focus, search.depth, expandedAll, expandedNodes]);

  const expandNode = (uid: string) => {
    setExpandedNodes((prev) => new Set(prev).add(uid));
  };

  // ELK lays the graph out asynchronously (spec §"Layout engine"), so the
  // canvas renders the last finished layout while a new one is computed. The
  // empty input is a real case — a filtered-away view — and must not wait.
  const { layout, pending: layoutPending } = useDependencyTreeLayout(
    visible?.nodes ?? [],
    visible?.edges ?? [],
  );

  const nodesByUid = useMemo(
    // collapseToDepth/layout hand back the same node references that went in,
    // so building from the filtered graph nodes keyed by the visible set is
    // exact — and keeps the prop's GraphNode type without a cast.
    () => {
      const vis = new Set(visible?.nodes.map((n) => n.uid) ?? []);
      return new Map(
        (filtered?.nodes ?? []).filter((n) => vis.has(n.uid)).map((n) => [n.uid, n]),
      );
    },
    [visible, filtered],
  );

  // Same option lists as the checks page: every check type of the org (plus
  // any the graph carries that the list lacks), and every check group.
  const { t: tChecks } = useTranslation("checks");
  const { data: checkTypes } = useCheckTypes(org);
  const typeOptions = useMemo(() => {
    const values = new Set((checkTypes ?? []).map((ct) => ct.type));
    for (const n of graph?.nodes ?? []) if (n.type) values.add(n.type);
    return [...values]
      .map((value) => ({ value, label: translatedCheckTypeLabel(tChecks, value) }))
      .sort((a, b) => a.label.localeCompare(b.label));
  }, [checkTypes, graph, tChecks]);
  // The graph carries group uids only; names come from the groups list.
  const groupNames = useMemo(
    () => new Map((checkGroups ?? []).map((g) => [g.uid, g.name] as const)),
    [checkGroups],
  );
  const groupOptions = useMemo(
    () => [
      ...[...(checkGroups ?? [])]
        .sort((a, b) => a.sortOrder - b.sortOrder)
        .map((g) => ({ value: g.slug, label: g.name })),
      { value: "none", label: tChecks("filters.ungrouped") },
    ],
    [checkGroups, tChecks],
  );
  // A uid in an older link reads as its slug, so the trigger names the group.
  const groupSelected = useMemo(() => {
    if (!search.group) return [];
    const g = (checkGroups ?? []).find((x) => x.uid === search.group);
    return [g ? g.slug : search.group];
  }, [checkGroups, search.group]);

  // Panel node: resolve from the full graph, not the visible set, so a
  // deep-linked `?sel=` whose node the current filters hide still opens the
  // panel instead of silently rendering nothing.
  const selectedNode = useMemo(
    () =>
      search.sel && graph
        ? graph.nodes.find((n) => n.uid === search.sel)
        : undefined,
    [graph, search.sel],
  );

  const totalFiltered = filtered?.nodes.length ?? 0;
  // Nothing hidden means "Expand all" would change nothing: say so instead
  // of offering a button that looks broken.
  const nothingHidden = (visible?.hiddenByNode.size ?? 0) === 0;
  const showCollapse = expandedAll || (expandedNodes.size > 0 && nothingHidden);
  const expandDisabled = totalFiltered > REFUSE_ABOVE;
  const needsExpandConfirm = totalFiltered > CONFIRM_ABOVE;
  const filtersActive =
    !!search.status || !!search.type || !!search.group || !!search.kind || !!search.q;
  const activeFilterCount =
    (search.status ? 1 : 0) +
    (search.type ? 1 : 0) +
    (search.group ? 1 : 0) +
    (search.kind ? 1 : 0) +
    (search.q ? 1 : 0);

  if (error) {
    return (
      <div className="space-y-6">
        <PageHeader
          icon={Network}
          title={t("title")}
          description={t("purpose")}
          docsHref="/docs/features/dependency-tree"
        />
        <QueryErrorView error={error} org={org} onRetry={() => refetch()} />
      </div>
    );
  }

  return (
    <div className="space-y-6">
      <PageHeader
        icon={Network}
        title={t("title")}
        description={t("purpose")}
        docsHref="/docs/features/dependency-tree"
        className="flex-wrap"
        actions={
          <div className="flex flex-wrap items-center gap-2">
            {showCollapse ? (
              <Button
                variant="outline"
                onClick={collapseAll}
                data-testid="dependency-tree-collapse"
              >
                {t("actions.collapse")}
              </Button>
            ) : nothingHidden ? (
              <Button
                variant="outline"
                disabled
                title={t("actions.nothingHiddenTitle")}
                data-testid="dependency-tree-expand-all"
              >
                {t("actions.expandAll")}
              </Button>
            ) : expandDisabled ? (
              <Button
                variant="outline"
                disabled
                title={t("actions.expandDisabledTitle")}
                data-testid="dependency-tree-expand-all"
              >
                {t("actions.expandAll")}
              </Button>
            ) : needsExpandConfirm ? (
              <Popover>
                <PopoverTrigger asChild>
                  <Button variant="outline" data-testid="dependency-tree-expand-all">
                    {t("actions.expandAll")}
                  </Button>
                </PopoverTrigger>
                <PopoverContent className="w-72 text-sm">
                  <p className="font-medium">{t("actions.expandConfirmTitle", { count: totalFiltered })}</p>
                  <p className="mt-1 text-muted-foreground">{t("actions.expandConfirmBody")}</p>
                  <div className="mt-3 flex justify-end gap-2">
                    <Button
                      variant="outline"
                      onClick={() => {
                        setExpandedAll(true);
                      }}
                      data-testid="dependency-tree-expand-confirm"
                    >
                      {t("actions.confirm")}
                    </Button>
                  </div>
                </PopoverContent>
              </Popover>
            ) : (
              <Button
                variant="outline"
                onClick={() => {
                  setExpandedAll(true);
                }}
                data-testid="dependency-tree-expand-all"
              >
                {t("actions.expandAll")}
              </Button>
            )}
            {/* The canvas only exists from md up, so Fit would do nothing below. */}
            <Button
              variant="outline"
              className="hidden md:inline-flex"
              onClick={() => fitRef.current?.()}
              aria-label={t("actions.fit")}
              data-testid="dependency-tree-fit"
            >
              <Maximize2 className="h-4 w-4 lg:mr-2" />
              <span className="hidden lg:inline">{t("actions.fit")}</span>
            </Button>
            <Button
              variant="outline"
              onClick={copyMermaid}
              title={t("actions.copyMermaidTitle")}
              aria-label={t("actions.copyMermaid")}
              data-testid="dependency-tree-copy-mermaid"
            >
              <Copy className="h-4 w-4 lg:mr-2" />
              <span className="hidden lg:inline">{t("actions.copyMermaid")}</span>
            </Button>
            <Button
              variant={search.disconnected === "1" ? "secondary" : "outline"}
              aria-pressed={search.disconnected === "1"}
              onClick={() =>
                setParam({ disconnected: search.disconnected === "1" ? undefined : "1" })
              }
              aria-label={t("filters.showDisconnected")}
              data-testid="dependency-tree-show-disconnected"
            >
              <Unlink className="h-4 w-4 sm:mr-2" />
              <span className="hidden sm:inline">{t("filters.showDisconnected")}</span>
            </Button>
            <Button
              variant="outline"
              onClick={() => refetch()}
              disabled={isRefetching}
              aria-label={t("common:refresh")}
              data-testid="dependency-tree-refresh"
            >
              <RefreshCw
                className={cn(
                  "h-4 w-4",
                  (isRefetching || layoutPending) && "animate-spin",
                )}
              />
            </Button>
          </div>
        }
      />

      {layout?.cycleDetected && (
        // §"Layout engine"/§6 of the acceptance criteria: a cycle seeded in
        // the DB is a data problem, not user error — the layout dropped one
        // edge and the page still renders.
        <div
          role="alert"
          className="flex items-start gap-3 rounded-xl border border-status-warning/40 bg-status-warning/10 p-4 text-sm text-foreground"
        >
          <AlertTriangle className="mt-0.5 h-5 w-5 shrink-0 text-status-warning-foreground" />
          <p>{t("cycle.banner")}</p>
        </div>
      )}

      {isLoading || !graph || !visible ? (
        <div className="space-y-3">
          <Skeleton className="h-10 w-full max-w-xl" />
          <Skeleton className="h-[420px] w-full rounded-xl" />
        </div>
      ) : graph.nodes.length === 0 ? (
        // Empty state (a): no dependencies anywhere in the org. Positive and
        // actionable — point at the checks list, where Edit → Dependencies
        // builds the first edge.
        <div className="space-y-3 rounded-xl border bg-card p-12 text-center shadow-card">
          <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-full bg-muted">
            <Network className="h-6 w-6 text-muted-foreground" />
          </div>
          <p className="text-sm font-medium text-foreground">{t("empty.noDependenciesTitle")}</p>
          <p className="mx-auto max-w-md text-xs text-muted-foreground">
            {t("empty.noDependenciesBody")}
          </p>
          <Button asChild data-testid="dependency-tree-empty-checks-link">
            <Link
              to="/orgs/$org/checks"
              params={{ org }}
              data-testid="dependency-tree-empty-checks-link"
            >
              {t("empty.noDependenciesAction")}
            </Link>
          </Button>
        </div>
      ) : visible.nodes.length === 0 ? (
        // Empty state (b): filters match nothing.
        <div className="space-y-3 rounded-xl border bg-card p-12 text-center shadow-card">
          <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-full bg-muted">
            <Search className="h-6 w-6 text-muted-foreground" />
          </div>
          <p className="text-sm font-medium text-foreground">{t("empty.noMatchesTitle")}</p>
          <p className="mx-auto max-w-sm text-xs text-muted-foreground">
            {t("empty.noMatchesBody")}
          </p>
          {filtersActive && (
            <Button variant="outline" onClick={clearFilters} data-testid="dependency-tree-empty-clear-filters">
              {t("empty.noMatchesAction")}
            </Button>
          )}
        </div>
      ) : (
        <>
          {/* The focus is a view state the user must be able to see and undo
              in one place: a highlighted bar naming the focused check, with
              its clear button right next to it (not among the page actions). */}
          {focusActive && search.focus && (
            <div
              className="flex flex-wrap items-center gap-3 rounded-xl border border-primary/30 bg-primary/5 px-4 py-2 text-sm"
              data-testid="dependency-tree-focus"
            >
              <LocateFixed className="h-4 w-4 shrink-0 text-primary" aria-hidden />
              <p
                className="min-w-0 flex-1 text-foreground"
                data-testid="dependency-tree-focus-label"
              >
                {t("focusedOn", {
                  name: nodesByUid.get(search.focus)?.name ?? search.focus,
                })}
              </p>
              <Button
                variant="outline"
                size="sm"
                onClick={() => setParam({ focus: undefined })}
                data-testid="dependency-tree-clear-focus"
              >
                <X className="mr-1 h-4 w-4" />
                {t("actions.clearFocus")}
              </Button>
            </div>
          )}

          {/* Filter bar: all state stays in the URL. Status is multi-select
              (FacetedFilter, same primitive as the checks list); type, group
              and edge kind are single-value Select/SegmentedControl. */}
          <div className="flex flex-wrap items-center gap-2">
            <FacetedFilter
              options={(STATUSES as readonly string[]).map((s) => ({
                value: s,
                label: t(`status.${s}`),
              }))}
              selected={statusSelected}
              onChange={(next) =>
                setParam({
                  status: serializeFacetedFilterParam(next) || undefined,
                })
              }
              title={t("filters.status")}
              testId="dependency-tree-status-filter"
            />
            <Input
              type="search"
              value={qInput}
              onChange={(e) => setQInput(e.target.value)}
              placeholder={t("filters.searchPlaceholder")}
              aria-label={t("filters.search")}
              data-testid="dependency-tree-search"
              className="w-full sm:max-w-xs"
            />
            <FacetedFilter
              options={typeOptions}
              selected={typeSelected}
              onChange={(next) =>
                setParam({ type: serializeFacetedFilterParam(next) || undefined })
              }
              title={t("filters.type")}
              testId="dependency-tree-type-filter"
              searchPlaceholder={tChecks("filters.typeSearchPlaceholder")}
            />
            {groupOptions.length > 1 && (
              <FacetedFilter
                options={groupOptions}
                selected={groupSelected}
                onChange={(next) => {
                  // Single-select, as on the checks page: keep only the option
                  // just ticked (unticking the current one clears the filter).
                  const added = next.find((v) => !groupSelected.includes(v));
                  setParam({ group: added });
                }}
                title={t("filters.group")}
                testId="dependency-tree-group-filter"
                searchPlaceholder={tChecks("filters.groupSearchPlaceholder")}
              />
            )}
            <SegmentedControl<EdgeKindFilter>
              value={search.kind ?? "all"}
              onValueChange={(v) => setParam({ kind: v === "all" ? undefined : v })}
              options={[
                { value: "all", label: t("filters.kindAll") },
                { value: "hard", label: t("filters.kindHard") },
                { value: "soft", label: t("filters.kindSoft") },
              ]}
              aria-label={t("filters.kind")}
            />
            {filtersActive && (
              <>
                <Badge
                  variant="secondary"
                  data-testid="dependency-tree-active-filter-count"
                >
                  {t("filters.activeCount", { count: activeFilterCount })}
                </Badge>
                <Button
                  variant="ghost"
                  onClick={clearFilters}
                  className="text-muted-foreground"
                  data-testid="dependency-tree-clear-filters"
                >
                  <X className="h-4 w-4 sm:mr-2" />
                  <span className="hidden sm:inline">{t("filters.clear")}</span>
                </Button>
              </>
            )}
          </div>

          {/* Mobile: the table replaces the SVG below `md` (spec §"Mobile" —
              no pan/zoom on phones; 375×667 must not scroll horizontally). */}
          <div className="hidden md:block">
            {layout ? (
            <DependencyTreeCanvas
              layout={layout}
              nodesByUid={nodesByUid}
              selectedUid={search.sel}
              focusedUid={focusActive ? search.focus : undefined}
              hiddenByNode={visible.hiddenByNode}
              onExpandNode={expandNode}
              onSelectNode={(uid) => setParam({ sel: uid ?? undefined })}
              onFocusNode={(uid) => setParam({ focus: uid ?? undefined })}
              groupNames={groupNames}
              registerFit={(fit) => {
                fitRef.current = fit;
              }}
            />
            ) : (
              // ELK's first pass is a lazy chunk + a synchronous layout call:
              // keep the same box so the page does not jump when it lands.
              <Skeleton className="h-[420px] w-full rounded-xl md:h-[clamp(420px,calc(100dvh-380px),760px)]" />
            )}
          </div>
          <DependencyTreeFallback
            graph={graph}
            visibleUids={new Set(visible.nodes.map((n) => n.uid))}
            selectedUid={search.sel}
            hiddenByNode={visible.hiddenByNode}
            onSelectNode={(uid) => setParam({ sel: uid ?? undefined })}
            groupNames={groupNames}
          />
        </>
      )}

      {/* Detail panel (spec §"Detail panel"): opened by node click, Enter on
          a focused node, or a row tap in the fallback table — all of which
          set `sel`. Bottom sheet on phones, right sheet from md up. */}
      <DependencyTreePanel
        node={selectedNode}
        org={org}
        groupNames={groupNames}
        open={!!selectedNode}
        side={isDesktop ? "right" : "bottom"}
        focusActive={!!selectedNode && search.focus === selectedNode.uid}
        onOpenChange={(next) => {
          if (!next) setParam({ sel: undefined });
        }}
        onFocus={(uid) => setParam({ focus: uid })}
        onClearFocus={() => setParam({ focus: undefined })}
      />
    </div>
  );
}
