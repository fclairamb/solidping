import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "@tanstack/react-router";
import { ArrowRight, ChevronRight } from "lucide-react";
import type { RecentFailureCheck, RecentFailuresResponse } from "@/api/hooks";
import { effectiveStatus } from "@/components/dashboard/glance-order";
import { SectionError } from "@/components/dashboard/section-error";
import { StatusBadge } from "@/components/shared/status-badge";
import { Badge } from "@/components/ui/badge";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { Skeleton } from "@/components/ui/skeleton";
import { formatResultTime } from "@/lib/check-detail-format";
import { cn } from "@/lib/utils";

interface RecentFailuresCardProps {
  org: string;
  /** Undefined while the first request is in flight or after it failed. */
  response: RecentFailuresResponse | undefined;
  isError: boolean;
  onRetry: () => void;
  /** Current time, so "today" moves on a dashboard left open overnight. */
  tickNow: number;
}

/**
 * The dashboard's "Recent failures" card (spec 2026-12-24-01): one row per
 * check with a failed run lately, incident or not. A row expands to its last
 * failed runs.
 */
export function RecentFailuresCard({
  org,
  response,
  isError,
  onRetry,
  tickNow,
}: RecentFailuresCardProps) {
  const { t } = useTranslation("dashboard");
  // Keyed by check, so open rows stay open through a refresh.
  const [open, setOpen] = useState<Record<string, boolean>>({});

  if (!response) {
    if (!isError) {
      return <Skeleton data-testid="recent-failures-skeleton" className="h-40 rounded-xl" />;
    }
    return (
      <Card data-testid="recent-failures">
        <CardContent className="p-6">
          <SectionError onRetry={onRetry} />
        </CardContent>
      </Card>
    );
  }

  const hours = response.window.hours;

  if (response.total === 0) {
    return (
      <Card data-testid="recent-failures">
        <CardContent
          className="px-4 py-3 text-sm text-muted-foreground sm:px-6"
          data-testid="recent-failures-empty"
        >
          {t("recentFailures.empty", { count: hours })}
        </CardContent>
      </Card>
    );
  }

  return (
    <Card data-testid="recent-failures">
      <CardHeader className="space-y-0 py-4">
        <CardTitle className="flex items-center gap-2 text-base font-semibold">
          {t("recentFailures.title")}
          <Badge
            variant="secondary"
            className="font-mono tabular-nums"
            data-testid="recent-failures-count"
          >
            {response.total}
          </Badge>
        </CardTitle>
        <CardDescription className="mt-0.5 text-xs text-muted-foreground">
          {t("recentFailures.description", { count: hours })}
        </CardDescription>
      </CardHeader>
      <CardContent className="p-0">
        <div className="divide-y border-t">
          {response.data.map((row) => (
            <RecentFailureRow
              key={row.checkUid}
              org={org}
              row={row}
              open={!!open[row.checkUid]}
              onOpenChange={(next) => setOpen((prev) => ({ ...prev, [row.checkUid]: next }))}
              now={new Date(tickNow)}
            />
          ))}
        </div>
      </CardContent>
      {response.total > response.data.length ? (
        <CardFooter
          className="justify-center border-t py-2.5 text-xs text-muted-foreground"
          data-testid="recent-failures-more"
        >
          {t("recentFailures.shown", { shown: response.data.length, total: response.total })}
        </CardFooter>
      ) : null}
    </Card>
  );
}

interface RecentFailureRowProps {
  org: string;
  row: RecentFailureCheck;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  now: Date;
}

function RecentFailureRow({ org, row, open, onOpenChange, now }: RecentFailureRowProps) {
  const { t } = useTranslation("dashboard");
  const name = row.checkName || row.checkSlug || row.checkUid;
  const latest = row.failures[0];
  const status = effectiveStatus({ uid: row.checkUid, status: row.checkStatus });
  const checkSearch = { graphPeriod: undefined, graphFull: undefined, region: undefined };

  return (
    <Collapsible
      open={open}
      onOpenChange={onOpenChange}
      data-testid="recent-failure-row"
      data-check-name={name}
    >
      {/* The whole row toggles: the trigger's `after` overlay covers it, and
          the links sit above that overlay, outside the button (axe
          nested-interactive). */}
      <div
        className={cn(
          "relative flex items-start gap-3 px-4 py-2.5 transition-colors hover:bg-muted/50 sm:items-center sm:px-6",
          !row.checkEnabled && "opacity-60",
        )}
      >
        <CollapsibleTrigger
          className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-0.5 text-left after:absolute after:inset-0 focus-visible:outline-none focus-visible:after:ring-2 focus-visible:after:ring-ring sm:flex-nowrap"
          aria-label={t("recentFailures.toggle", { name })}
          data-testid="recent-failure-toggle"
        >
          <ChevronRight
            aria-hidden="true"
            className={cn(
              "h-4 w-4 shrink-0 text-muted-foreground transition-transform",
              open && "rotate-90",
            )}
          />
          <span className="order-2 shrink-0 font-mono text-xs tabular-nums text-muted-foreground sm:order-1">
            {latest ? formatResultTime(latest.periodStart, now) : null}
          </span>
          <span className="order-1 min-w-0 flex-1 truncate text-sm font-medium text-foreground sm:order-2 sm:max-w-[30%] sm:flex-none">
            {name}
          </span>
          <span className="order-3 hidden shrink-0 rounded border px-1.5 py-px font-mono text-[10px] uppercase text-muted-foreground md:inline-flex">
            {row.checkType}
          </span>
          {/* Forces the reason onto a second line on a phone. */}
          <span aria-hidden="true" className="order-3 basis-full sm:hidden" />
          <span
            className="relative z-10 order-4 min-w-0 flex-1 truncate pl-6 text-xs text-muted-foreground sm:pl-0"
            title={latest?.failureReason}
            data-testid="recent-failure-reason"
          >
            {latest?.failureReason}
          </span>
          <span
            className="order-5 shrink-0 font-mono text-xs tabular-nums text-muted-foreground"
            data-testid="recent-failure-total"
          >
            <span className="hidden sm:inline">
              {t("recentFailures.failedRuns", { count: row.failureCount })}
            </span>
            <span className="sm:hidden">
              {t("recentFailures.shortCount", { count: row.failureCount })}
            </span>
          </span>
        </CollapsibleTrigger>

        <div className="relative z-10 flex shrink-0 flex-col items-end gap-1 sm:flex-row sm:items-center sm:gap-3">
          {row.incident ? (
            <Link
              to="/orgs/$org/incidents/$incidentUid"
              params={{ org, incidentUid: row.incident.uid }}
              className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs font-semibold text-muted-foreground hover:text-foreground"
              data-testid="recent-failure-incident"
            >
              #{row.incident.number}
            </Link>
          ) : null}
          {!row.checkEnabled ? (
            <Badge variant="outline" className="text-[10px]">
              {t("recentFailures.disabled")}
            </Badge>
          ) : null}
          <span data-testid="recent-failure-status">
            <StatusBadge status={status} className="shrink-0" />
          </span>
        </div>
      </div>

      <CollapsibleContent>
        <ul className="border-t bg-muted/30">
          {row.failures.map((run) => (
            <li key={run.uid}>
              <Link
                to="/orgs/$org/checks/$checkUid/results/$resultUid"
                params={{ org, checkUid: row.checkUid, resultUid: run.uid }}
                search={{ region: undefined }}
                className="flex items-center gap-3 py-1.5 pl-10 pr-4 text-xs hover:bg-muted/60 sm:pl-12 sm:pr-6"
                aria-label={t("recentFailures.openRun", {
                  time: formatResultTime(run.periodStart, now),
                })}
                data-testid="recent-failure-run"
              >
                <span className="shrink-0 font-mono tabular-nums text-muted-foreground">
                  {formatResultTime(run.periodStart, now)}
                </span>
                <span className="min-w-0 flex-1 truncate" title={run.failureReason}>
                  {run.failureReason}
                </span>
                {run.region ? (
                  <span className="shrink-0 font-mono text-muted-foreground">{run.region}</span>
                ) : null}
                {run.durationMs !== undefined ? (
                  <span className="hidden shrink-0 font-mono tabular-nums text-muted-foreground sm:inline">
                    {Math.round(run.durationMs)}ms
                  </span>
                ) : null}
              </Link>
            </li>
          ))}
          <li>
            <Link
              to="/orgs/$org/checks/$checkUid"
              params={{ org, checkUid: row.checkUid }}
              search={checkSearch}
              className="flex items-center gap-1 py-2 pl-10 pr-4 text-xs font-medium text-primary hover:underline sm:pl-12"
              data-testid="recent-failure-open-check"
            >
              {row.failureCount > row.failures.length
                ? t("recentFailures.openCheckAll", { count: row.failureCount })
                : t("recentFailures.openCheck")}
              <ArrowRight className="h-3 w-3" />
            </Link>
          </li>
        </ul>
      </CollapsibleContent>
    </Collapsible>
  );
}
