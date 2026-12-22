import { useState } from "react";
import type { KeyboardEvent as ReactKeyboardEvent, PointerEvent as ReactPointerEvent, ReactNode } from "react";
import { Link } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { ExternalLink, MousePointerClick, X } from "lucide-react";

import { useCheck, useIncidents } from "@/api/hooks";
import { Button } from "@/components/ui/button";
import { Kbd } from "@/components/ui/kbd";
import { Skeleton } from "@/components/ui/skeleton";
import { CheckStatusBadge, SampleBadge, InvertedBadge, checkDotTitle } from "@/components/checks/sample";
import { StatusDot } from "@/components/shared/status-dot";
import { CheckSummaryCards } from "@/components/checks/check-summary-cards";
import { ResponseTimeChart } from "@/components/checks/response-time-chart";
import { CheckLastResultCard } from "@/components/checks/detail/check-last-result-card";
import { CheckRecentIncidentsCard } from "@/components/checks/detail/check-recent-incidents-card";
import { parsePeriodMs } from "@/lib/check-detail-format";
import {
  LIST_KEY_STEP,
  LIST_MAX_HEIGHT,
  LIST_MIN_HEIGHT,
  clampListHeight,
  readListHeight,
  writeListHeight,
} from "@/lib/check-split-view";
import { cn } from "@/lib/utils";

// Split view of the checks page (issue 154, step 3), webmail style: the list
// on top in a pane of its own height, a compact read of one check below it
// (status, uptime, response time, last result, recent incidents), built from
// the check page's own sections. Everything that edits the check stays on its
// full page, one click away.

interface CheckSplitViewProps {
  /** Off: the list renders as is, with no pane around it. */
  active: boolean;
  org: string;
  /** Uid (or slug) of the previewed check; undefined shows the empty state. */
  checkUid: string | undefined;
  onClose: () => void;
  /** The list, shown in the top pane. */
  children: ReactNode;
}

export function CheckSplitView({ active, children, ...rest }: CheckSplitViewProps) {
  if (!active) return <>{children}</>;
  return <SplitPanes {...rest}>{children}</SplitPanes>;
}

function SplitPanes({ org, checkUid, onClose, children }: Omit<CheckSplitViewProps, "active">) {
  const { t } = useTranslation("checks");
  const [height, setHeight] = useState(readListHeight);

  // The separator sits between the panes: dragging down grows the list.
  const [drag, setDrag] = useState<{ startY: number; startHeight: number } | null>(null);
  const onPointerDown = (event: ReactPointerEvent<HTMLDivElement>) => {
    event.preventDefault();
    event.currentTarget.setPointerCapture(event.pointerId);
    setDrag({ startY: event.clientY, startHeight: height });
  };
  const onPointerMove = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (!drag) return;
    setHeight(clampListHeight(drag.startHeight + event.clientY - drag.startY));
  };
  const endDrag = () => {
    if (!drag) return;
    setDrag(null);
    writeListHeight(height);
  };
  const onSeparatorKey = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    let next: number | null = null;
    if (event.key === "ArrowDown") next = height + LIST_KEY_STEP;
    else if (event.key === "ArrowUp") next = height - LIST_KEY_STEP;
    else if (event.key === "Home") next = LIST_MIN_HEIGHT;
    else if (event.key === "End") next = LIST_MAX_HEIGHT;
    if (next === null) return;
    event.preventDefault();
    const clamped = clampListHeight(next);
    setHeight(clamped);
    writeListHeight(clamped);
  };

  return (
    <div className="space-y-0" data-testid="check-split-view">
      <div
        className="overflow-y-auto overscroll-contain rounded-xl border bg-background/40 p-2"
        style={{ height }}
        data-testid="check-split-list"
      >
        <div className="space-y-6">{children}</div>
      </div>
      <div
        role="separator"
        aria-orientation="horizontal"
        aria-label={t("splitView.resize")}
        aria-valuemin={LIST_MIN_HEIGHT}
        aria-valuemax={LIST_MAX_HEIGHT}
        aria-valuenow={height}
        tabIndex={0}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={endDrag}
        onPointerCancel={endDrag}
        onKeyDown={onSeparatorKey}
        data-testid="check-preview-resize"
        className={cn(
          "group/sep flex h-4 cursor-row-resize touch-none items-center justify-center rounded",
          "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
        )}
      >
        <span className="h-1 w-12 rounded-full bg-border transition-colors group-hover/sep:bg-muted-foreground" />
      </div>
      <section
        aria-label={t("splitView.paneLabel")}
        data-testid="check-preview-pane"
        className="rounded-xl border bg-card shadow-card"
      >
        {checkUid ? (
          <CheckPreview key={checkUid} org={org} checkUid={checkUid} onClose={onClose} />
        ) : (
          <div className="flex flex-col items-center gap-3 p-10 text-center" data-testid="check-preview-empty">
            <div className="flex h-10 w-10 items-center justify-center rounded-full bg-muted">
              <MousePointerClick className="h-5 w-5 text-muted-foreground" />
            </div>
            <p className="text-sm font-medium">{t("splitView.empty")}</p>
            <p className="text-xs text-muted-foreground">
              {t("splitView.emptyHintBefore")} <Kbd>j</Kbd> <Kbd>k</Kbd> {t("splitView.emptyHintAfter")}
            </p>
          </div>
        )}
      </section>
    </div>
  );
}

function CheckPreview({ org, checkUid, onClose }: { org: string; checkUid: string; onClose: () => void }) {
  const { t } = useTranslation("checks");
  const { data: check, isLoading, error } = useCheck(org, checkUid, { refetchInterval: 30_000 });
  // /incidents wants the resolved uid, never a slug (see the check page).
  const { data: incidents } = useIncidents(org, {
    checkUid: check?.uid,
    size: 10,
    enabled: !!check?.uid,
  });

  if (isLoading) {
    return (
      <div className="space-y-4 p-4" data-testid="check-preview-loading">
        <Skeleton className="h-7 w-2/3" />
        <Skeleton className="h-24 w-full" />
        <Skeleton className="h-48 w-full" />
      </div>
    );
  }

  if (error || !check) {
    return (
      <div className="space-y-3 p-6 text-center" data-testid="check-preview-error">
        <p className="text-sm text-muted-foreground">{t("splitView.notFound")}</p>
        <Button variant="outline" size="sm" onClick={onClose} data-testid="check-preview-error-close">
          {t("splitView.close")}
        </Button>
      </div>
    );
  }

  const name = check.name || check.slug || check.uid.slice(0, 8);
  return (
    <div className="space-y-4 p-4" data-testid="check-preview" data-check-uid={check.uid}>
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 items-center gap-2">
            <StatusDot
              status={check.status ?? check.lastResult?.status}
              enabled={check.enabled}
              title={checkDotTitle(check, t)}
            />
            <h2 className="min-w-0 truncate text-base font-semibold" data-testid="check-preview-name">
              {name}
            </h2>
            <CheckStatusBadge check={check} />
            {check.sample && <SampleBadge />}
            {check.inverted && <InvertedBadge />}
          </div>
          {check.slug && <p className="mt-0.5 truncate font-mono text-xs text-muted-foreground">{check.slug}</p>}
        </div>
        <Button asChild variant="outline" size="sm" data-testid="check-preview-open">
          <Link
            to="/orgs/$org/checks/$checkUid"
            params={{ org, checkUid: check.uid }}
            search={{ graphPeriod: undefined, graphFull: undefined, region: undefined }}
            data-testid="check-preview-open"
          >
            <ExternalLink className="mr-1.5 h-3.5 w-3.5" />
            {t("splitView.openFull")}
          </Link>
        </Button>
        <Button
          variant="ghost"
          size="icon"
          className="h-8 w-8"
          onClick={onClose}
          aria-label={t("splitView.close")}
          title={t("splitView.close")}
          data-testid="check-preview-close"
        >
          <X className="h-4 w-4" />
        </Button>
      </div>

      <div className="grid gap-4 xl:grid-cols-2">
        <div className="min-w-0 space-y-4">
          <CheckSummaryCards
            org={org}
            check={check}
            totalIncidents={incidents?.total ?? incidents?.data?.length ?? 0}
          />
          <ResponseTimeChart
            org={org}
            checkUid={check.uid}
            periodMs={parsePeriodMs(check.period)}
            createdAt={check.createdAt}
          />
        </div>
        <div className="min-w-0 space-y-4">
          <CheckLastResultCard org={org} checkUid={check.uid} check={check} />
          <CheckRecentIncidentsCard org={org} checkUid={check.uid} incidents={incidents?.data} />
        </div>
      </div>
    </div>
  );
}
