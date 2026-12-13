import { useState } from "react";
import type { KeyboardEvent as ReactKeyboardEvent, PointerEvent as ReactPointerEvent } from "react";
import { Link } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { ExternalLink, MousePointerClick, X } from "lucide-react";

import { useCheck, useIncidents } from "@/api/hooks";
import { Button } from "@/components/ui/button";
import { Kbd } from "@/components/ui/kbd";
import { Skeleton } from "@/components/ui/skeleton";
import { StatusBadge } from "@/components/shared/status-badge";
import { StatusDot } from "@/components/shared/status-dot";
import { CheckSummaryCards } from "@/components/checks/check-summary-cards";
import { ResponseTimeChart } from "@/components/checks/response-time-chart";
import { CheckLastResultCard } from "@/components/checks/detail/check-last-result-card";
import { CheckRecentIncidentsCard } from "@/components/checks/detail/check-recent-incidents-card";
import { parsePeriodMs } from "@/lib/check-detail-format";
import {
  PREVIEW_KEY_STEP,
  PREVIEW_MAX_WIDTH,
  PREVIEW_MIN_WIDTH,
  clampPreviewWidth,
  readPreviewWidth,
  writePreviewWidth,
} from "@/lib/check-split-view";
import { cn } from "@/lib/utils";

// Preview pane of the checks split view (issue 154, step 3): a compact read of
// one check (status, uptime, response time, last result, recent incidents)
// beside the list, built from the check page's own sections. Everything that
// edits the check stays on its full page, one click away.

interface CheckPreviewPaneProps {
  org: string;
  /** Uid (or slug) of the previewed check; undefined shows the empty state. */
  checkUid: string | undefined;
  onClose: () => void;
  className?: string;
}

export function CheckPreviewPane({ org, checkUid, onClose, className }: CheckPreviewPaneProps) {
  const { t } = useTranslation("checks");
  const [width, setWidth] = useState(readPreviewWidth);

  // The separator sits on the pane's left edge: dragging left widens it.
  const [drag, setDrag] = useState<{ startX: number; startWidth: number } | null>(null);
  const onPointerDown = (event: ReactPointerEvent<HTMLDivElement>) => {
    event.preventDefault();
    event.currentTarget.setPointerCapture(event.pointerId);
    setDrag({ startX: event.clientX, startWidth: width });
  };
  const onPointerMove = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (!drag) return;
    setWidth(clampPreviewWidth(drag.startWidth - (event.clientX - drag.startX)));
  };
  const endDrag = () => {
    if (!drag) return;
    setDrag(null);
    writePreviewWidth(width);
  };
  const onSeparatorKey = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    let next: number | null = null;
    if (event.key === "ArrowLeft") next = width + PREVIEW_KEY_STEP;
    else if (event.key === "ArrowRight") next = width - PREVIEW_KEY_STEP;
    else if (event.key === "Home") next = PREVIEW_MAX_WIDTH;
    else if (event.key === "End") next = PREVIEW_MIN_WIDTH;
    if (next === null) return;
    event.preventDefault();
    const clamped = clampPreviewWidth(next);
    setWidth(clamped);
    writePreviewWidth(clamped);
  };

  return (
    <aside
      aria-label={t("splitView.paneLabel")}
      data-testid="check-preview-pane"
      className={cn("relative shrink-0 self-start lg:sticky lg:top-4", className)}
      style={{ width }}
    >
      <div
        role="separator"
        aria-orientation="vertical"
        aria-label={t("splitView.resize")}
        aria-valuemin={PREVIEW_MIN_WIDTH}
        aria-valuemax={PREVIEW_MAX_WIDTH}
        aria-valuenow={width}
        tabIndex={0}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={endDrag}
        onPointerCancel={endDrag}
        onKeyDown={onSeparatorKey}
        data-testid="check-preview-resize"
        className="absolute -left-3 top-0 bottom-0 w-3 cursor-col-resize touch-none rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring after:absolute after:inset-y-2 after:left-1/2 after:w-px after:-translate-x-1/2 after:bg-transparent hover:after:bg-border"
      />
      <div className="max-h-[calc(100vh-2rem)] overflow-y-auto rounded-xl border bg-card shadow-card">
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
      </div>
    </aside>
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
            <StatusDot status={check.status ?? check.lastResult?.status} enabled={check.enabled} />
            <h2 className="min-w-0 truncate text-base font-semibold" data-testid="check-preview-name">
              {name}
            </h2>
            <StatusBadge status={check.status ?? check.lastResult?.status} />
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

      <CheckLastResultCard org={org} checkUid={check.uid} check={check} />

      <CheckRecentIncidentsCard org={org} checkUid={check.uid} incidents={incidents?.data} />
    </div>
  );
}
