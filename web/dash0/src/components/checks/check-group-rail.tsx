import { useEffect, useMemo, useRef, useState } from "react";
import type { KeyboardEvent as ReactKeyboardEvent, PointerEvent as ReactPointerEvent, ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { FolderTree, PanelLeftClose } from "lucide-react";

import type { CheckGroup } from "@/api/hooks";
import { Button } from "@/components/ui/button";
import { StatusDot } from "@/components/shared/status-dot";
import { flattenGroupTree } from "@/lib/check-group-tree";
import {
  RAIL_KEY_STEP,
  RAIL_MAX_WIDTH,
  RAIL_MIN_WIDTH,
  type RailCounts,
  clampRailWidth,
  railCounts,
  readRailWidth,
  writeRailWidth,
} from "@/lib/check-group-rail";
import { cn } from "@/lib/utils";

// Group rail of the checks page (issue 154, step 2): the group tree beside
// the list on wide screens, webmail-folder style. It only drives the existing
// `?group=` filter, so a selection is a URL like any other and the phone
// layout (which never renders the rail) keeps the Group filter chip. The
// built-in "All checks" and "Ungrouped" entries carry counts too (issue
// 1617), fed by the org's check stats.

interface CheckGroupRailProps {
  groups: readonly CheckGroup[];
  /** The current `?group=` value: a slug, "none", or undefined for all. */
  selected: string | undefined;
  onSelect: (slug: string | undefined) => void;
  onHide: () => void;
  /** Count for the "All checks" entry (issue 1617): the org's total from
   * GET /checks/stats. Undefined while the stats load, which shows nothing,
   * like any group counter before its group data arrives. */
  allCount?: number;
  /** Count for the "Ungrouped" entry (issue 1617): checks belonging to no
   * group, from the same stats endpoint scoped with checkGroupUid "none". */
  ungroupedCount?: number;
  className?: string;
}

export function CheckGroupRail({
  groups,
  selected,
  onSelect,
  onHide,
  allCount,
  ungroupedCount,
  className,
}: CheckGroupRailProps) {
  const { t } = useTranslation("checks");
  const entries = useMemo(() => flattenGroupTree(groups), [groups]);
  const counts = useMemo(() => railCounts(groups), [groups]);

  const [width, setWidth] = useState(readRailWidth);

  const drag = useRef<{ startX: number; startWidth: number } | null>(null);
  const onPointerDown = (event: ReactPointerEvent<HTMLDivElement>) => {
    event.preventDefault();
    event.currentTarget.setPointerCapture(event.pointerId);
    drag.current = { startX: event.clientX, startWidth: width };
  };
  const onPointerMove = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (!drag.current) return;
    setWidth(clampRailWidth(drag.current.startWidth + event.clientX - drag.current.startX));
  };
  const endDrag = () => {
    if (!drag.current) return;
    drag.current = null;
    writeRailWidth(width);
  };
  const onSeparatorKey = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    let next: number | null = null;
    if (event.key === "ArrowLeft") next = width - RAIL_KEY_STEP;
    else if (event.key === "ArrowRight") next = width + RAIL_KEY_STEP;
    else if (event.key === "Home") next = RAIL_MIN_WIDTH;
    else if (event.key === "End") next = RAIL_MAX_WIDTH;
    if (next === null) return;
    event.preventDefault();
    const clamped = clampRailWidth(next);
    setWidth(clamped);
    writeRailWidth(clamped);
  };

  // Keep the selected entry visible when the page opens on a deep group.
  const listRef = useRef<HTMLUListElement>(null);
  useEffect(() => {
    const el = listRef.current?.querySelector<HTMLElement>('[aria-current="true"]');
    el?.scrollIntoView?.({ block: "nearest" });
  }, [selected]);

  const item = (
    key: string,
    slug: string | undefined,
    label: string,
    depth: number,
    lead?: ReactNode,
    trail?: ReactNode,
  ) => {
    const active = selected === slug;
    return (
      <li key={key}>
        <button
          type="button"
          onClick={() => onSelect(slug)}
          aria-current={active ? "true" : undefined}
          data-testid="check-group-rail-item"
          data-group-slug={slug ?? ""}
          className={cn(
            "flex w-full items-center gap-2 rounded-md py-1.5 pr-2 text-left text-sm transition-colors",
            "hover:bg-accent hover:text-accent-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
            active ? "bg-accent font-medium text-accent-foreground" : "text-foreground",
          )}
          style={{ paddingLeft: `${8 + depth * 14}px` }}
        >
          {lead}
          <span className="min-w-0 flex-1 truncate">{label}</span>
          {trail}
        </button>
      </li>
    );
  };

  const badge = (c: RailCounts | undefined) => {
    if (!c) return null;
    if (c.failing > 0) {
      return (
        <span
          className="rounded-full border border-status-error/25 bg-status-error/15 px-1.5 text-xs font-semibold tabular-nums text-status-error-foreground"
          title={t("groupRail.failing", { count: c.failing })}
          data-testid="check-group-rail-failing"
        >
          {c.failing}
          <span className="sr-only"> {t("groupRail.failing", { count: c.failing })}</span>
        </span>
      );
    }
    return (
      <span
        className="text-xs tabular-nums text-muted-foreground"
        title={t("groupRail.total", { count: c.total })}
        data-testid="check-group-rail-total"
      >
        {c.total}
      </span>
    );
  };

  // The two built-in entries have no group entity behind them, so their
  // counts come from the org's check stats (issue 1617) instead of the
  // groups' memberStatusCounts. A plain grey count — the style of a group
  // with nothing down — never the red failing badge.
  const countBadge = (n: number | undefined) =>
    badge(n === undefined ? undefined : { total: n, failing: 0 });

  return (
    <aside
      aria-label={t("groupRail.title")}
      data-testid="check-group-rail"
      className={cn("relative shrink-0 self-start lg:sticky lg:top-4", className)}
      style={{ width }}
    >
      <div className="flex max-h-[calc(100vh-2rem)] flex-col rounded-xl border bg-card shadow-card">
        <div className="flex items-center justify-between gap-2 border-b px-3 py-2">
          <span className="flex items-center gap-2 text-xs font-semibold uppercase tracking-wide text-muted-foreground">
            <FolderTree className="h-3.5 w-3.5" />
            {t("groupRail.title")}
          </span>
          <Button
            variant="ghost"
            size="icon"
            className="h-7 w-7"
            onClick={onHide}
            aria-label={t("groupRail.hide")}
            title={t("groupRail.hide")}
            data-testid="check-group-rail-hide"
          >
            <PanelLeftClose className="h-4 w-4" />
          </Button>
        </div>
        <ul ref={listRef} className="space-y-0.5 overflow-y-auto p-1.5">
          {item("all", undefined, t("groupRail.all"), 0, undefined, countBadge(allCount))}
          {entries.map(({ group, depth }) =>
            item(
              group.uid,
              group.slug,
              group.name,
              depth,
              <StatusDot status={group.status} className="h-2 w-2" />,
              badge(counts.get(group.uid)),
            ),
          )}
          {item("none", "none", t("filters.ungrouped"), 0, undefined, countBadge(ungroupedCount))}
        </ul>
      </div>
      {/* Drag (or arrow keys) to resize; the width is kept per browser. */}
      <div
        role="separator"
        aria-orientation="vertical"
        aria-label={t("groupRail.resize")}
        aria-valuemin={RAIL_MIN_WIDTH}
        aria-valuemax={RAIL_MAX_WIDTH}
        aria-valuenow={width}
        tabIndex={0}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={endDrag}
        onPointerCancel={endDrag}
        onKeyDown={onSeparatorKey}
        data-testid="check-group-rail-resize"
        className="absolute -right-3 top-0 bottom-0 w-3 cursor-col-resize touch-none rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring after:absolute after:inset-y-2 after:left-1/2 after:w-px after:-translate-x-1/2 after:bg-transparent hover:after:bg-border"
      />
    </aside>
  );
}
