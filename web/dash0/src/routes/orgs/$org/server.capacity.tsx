import { createFileRoute } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { Loader2 } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { QueryErrorView } from "@/components/shared/error-views";
import { cn } from "@/lib/utils";
import {
  useLastSchedulingReview,
  useRegions,
  useSchedulingReview,
  type RegionCapacity,
  type RegionDefinition,
} from "@/api/hooks";
import {
  WARN_UTILIZATION,
  adviceText,
  axisTicks,
  capacityRegionId,
  capacityRegionLabel,
  formatSecondOfHour,
  peakUtilization,
  slowPeakUtilization,
  WORKER_SIZING_DOCS,
  capacityStatus,
  statusVariant,
} from "@/lib/capacity";

export const Route = createFileRoute("/orgs/$org/server/capacity")({
  component: CapacityPage,
});

// CapacityPage shows, per region, whether the check workers are sized for
// the load: the daily scheduling review's sizing, run now as a dry run.
function CapacityPage() {
  const { t, i18n } = useTranslation(["server", "common"]);
  const { org } = Route.useParams();
  const review = useSchedulingReview();
  const last = useLastSchedulingReview(true);
  const { data: regionsData } = useRegions(org);

  if (review.isLoading) {
    return (
      <div className="flex items-center justify-center py-12">
        <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
      </div>
    );
  }

  if (review.error || !review.data) {
    return (
      <QueryErrorView
        error={review.error ?? new Error("empty response")}
        org={org}
        onRetry={() => review.refetch()}
      />
    );
  }

  const report = review.data;
  const sizing = report.sizing ?? [];
  const moves = report.spread.moves?.length ?? 0;
  const formatDate = (iso: string) =>
    new Date(iso).toLocaleString(i18n.language, {
      dateStyle: "medium",
      timeStyle: "short",
    });

  return (
    <div className="space-y-6" data-testid="capacity-page">
      <Card>
        <CardHeader>
          <CardTitle>{t("server:capacity.title")}</CardTitle>
          <CardDescription>
            {t("server:capacity.description")}{" "}
            <a
              href={WORKER_SIZING_DOCS}
              className="underline"
              data-testid="capacity-docs-link"
            >
              {t("server:capacity.docs")}
            </a>
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-1 text-sm text-muted-foreground">
          <p data-testid="capacity-summary">
            {t("server:capacity.summary", {
              count: report.checks,
              movable: report.movableChecks,
              moves,
            })}
          </p>
          <p data-testid="capacity-last-review">
            {last.data
              ? t("server:capacity.lastReview", { date: formatDate(last.data.at) })
              : t("server:capacity.noLastReview")}
          </p>
        </CardContent>
      </Card>

      {sizing.length === 0 ? (
        <p className="text-sm text-muted-foreground" data-testid="capacity-empty">
          {t("server:capacity.empty")}
        </p>
      ) : (
        sizing.map((region) => (
          <RegionCard
            key={region.key ?? region.region}
            sizing={region}
            regions={regionsData?.regions}
            org={org}
          />
        ))
      )}
    </div>
  );
}

function RegionCard({
  sizing,
  regions,
  org,
}: {
  sizing: RegionCapacity;
  regions: RegionDefinition[] | undefined;
  org: string;
}) {
  const { t } = useTranslation(["server"]);
  const utilization = peakUtilization(sizing);
  const slowUtilization = slowPeakUtilization(sizing);
  const slug = capacityRegionId(sizing);

  const stats = [
    { key: "workers", label: t("server:capacity.workers"), value: String(sizing.workers) },
    {
      key: "runners",
      label: t("server:capacity.runners"),
      value: String(sizing.capacity),
      hint:
        sizing.fastLaneReserved > 0
          ? t("server:capacity.fastLaneHint", { count: sizing.fastLaneReserved })
          : undefined,
    },
    { key: "avg", label: t("server:capacity.avgBusy"), value: sizing.avgBusy.toFixed(1) },
    {
      key: "peak",
      label: t("server:capacity.peakBusy"),
      value: sizing.peakBusy.toFixed(1),
      hint:
        utilization !== null
          ? t("server:capacity.ofRunners", { percent: Math.round(utilization * 100) })
          : undefined,
    },
    {
      key: "delay",
      label: t("server:capacity.delayP95"),
      value: t("server:capacity.ms", { value: Math.round(sizing.delayP95Ms) }),
    },
    {
      key: "recommended",
      label: t("server:capacity.recommended"),
      value: sizing.recommendedCapacity > 0 ? String(sizing.recommendedCapacity) : "–",
    },
  ];

  return (
    <Card data-testid={`capacity-region-${slug}`}>
      <CardHeader>
        <div className="flex flex-wrap items-center gap-2">
          <CardTitle>
            {capacityRegionLabel(t, regions, sizing.region, sizing.organization, org)}
          </CardTitle>
          <Badge
            variant={statusVariant(capacityStatus(sizing))}
            data-testid={`capacity-verdict-${slug}`}
          >
            {t(`server:capacity.verdict.${capacityStatus(sizing)}`)}
          </Badge>
        </div>
        <CardDescription data-testid={`capacity-advice-${slug}`}>
          {adviceText(t, sizing)}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-6">
        <dl className="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-6">
          {stats.map((stat) => (
            <div key={stat.key} className="space-y-1">
              <dt className="text-xs text-muted-foreground">{stat.label}</dt>
              <dd className="text-lg font-semibold tabular-nums">{stat.value}</dd>
              {stat.hint && (
                <dd className="text-xs text-muted-foreground">{stat.hint}</dd>
              )}
            </div>
          ))}
        </dl>

        {utilization !== null && (
          <UtilizationBar
            label={t("server:capacity.utilization")}
            utilization={utilization}
            load={sizing.peakBusy}
            total={sizing.capacity}
            testId={`capacity-utilization-${slug}`}
          />
        )}
        {slowUtilization !== null && (
          <UtilizationBar
            label={t("server:capacity.slowUtilization", {
              count: sizing.capacity - sizing.fastLaneReserved,
            })}
            utilization={slowUtilization}
            load={sizing.slowPeakBusy ?? 0}
            total={sizing.capacity - sizing.fastLaneReserved}
            testId={`capacity-slow-utilization-${slug}`}
          />
        )}

        {sizing.minutePeaks && sizing.minutePeaks.length > 0 && (
          <MinuteChart peaks={sizing.minutePeaks} capacity={sizing.capacity} />
        )}

        {sizing.busiestSeconds && sizing.busiestSeconds.length > 0 && (
          <div className="space-y-2">
            <h3 className="text-sm font-semibold">{t("server:capacity.busiestSeconds")}</h3>
            <p className="text-xs text-muted-foreground">
              {t("server:capacity.busiestSecondsHelp")}
            </p>
            <ul className="flex flex-wrap gap-2" data-testid={`capacity-busiest-${slug}`}>
              {sizing.busiestSeconds.map((s) => (
                <li key={s.second}>
                  <Badge variant="outline" className="tabular-nums">
                    {t("server:capacity.secondLoad", {
                      second: formatSecondOfHour(s.second),
                      load: s.load.toFixed(1),
                    })}
                  </Badge>
                </li>
              ))}
            </ul>
          </div>
        )}
      </CardContent>
    </Card>
  );
}

// UTILIZATION_TICKS are the percentages labelled under a utilization bar,
// beside the warning mark (labelled on its own). Ticks too close to the mark
// are left out so the labels never overlap.
const UTILIZATION_TICKS = [0, 20, 40, 60, 80, 100].filter(
  (tick) => Math.abs(tick - WARN_UTILIZATION * 100) >= 15,
);

// UtilizationBar: the busiest second against the runners, with a percentage
// axis below and the runner counts above it: the peak at the end of the bar,
// the 70 % mark past which "add" is advised, and the runners at the end.
function UtilizationBar({
  label,
  utilization,
  load,
  total,
  testId,
}: {
  label: string;
  utilization: number;
  load: number;
  total: number;
  testId: string;
}) {
  const { t } = useTranslation(["server"]);
  const pct = Math.min(100, utilization * 100);
  const over = utilization > WARN_UTILIZATION;
  const warnPct = WARN_UTILIZATION * 100;
  const warnRunners = Math.round(WARN_UTILIZATION * total * 10) / 10;
  // The peak's label is dropped where it would sit on another one.
  const showLoad = Math.abs(pct - warnPct) >= 8 && pct <= 92;

  return (
    <div className="space-y-1" data-testid={testId}>
      <div className="flex justify-between gap-2 text-xs text-muted-foreground">
        <span>
          {label}{" "}
          <span
            className={cn(
              "font-semibold tabular-nums",
              over ? "text-status-warning" : "text-foreground",
            )}
            data-testid={`${testId}-value`}
          >
            {Math.round(utilization * 100)} %
          </span>
        </span>
        <span className="shrink-0 tabular-nums">
          {t("server:capacity.warnAt", { percent: warnPct })}
        </span>
      </div>
      <div
        className="relative h-4 text-[10px] text-muted-foreground tabular-nums"
        data-testid={`${testId}-runners`}
      >
        {showLoad && (
          <span
            className={cn(
              "absolute top-0 font-semibold",
              pct < 4 ? "left-0" : "-translate-x-1/2",
              over ? "text-status-warning" : "text-foreground",
            )}
            style={pct < 4 ? undefined : { left: `${pct}%` }}
            title={t("server:capacity.runnersValue", { value: load.toFixed(1) })}
          >
            {load.toFixed(1)}
          </span>
        )}
        <span
          className="absolute top-0 -translate-x-1/2"
          style={{ left: `${warnPct}%` }}
          title={t("server:capacity.runnersValue", { value: warnRunners })}
        >
          {warnRunners}
        </span>
        <span
          className="absolute right-0 top-0"
          title={t("server:capacity.runnersValue", { value: total })}
        >
          {total}
        </span>
      </div>
      <div
        className="relative h-2 w-full rounded-full bg-muted"
        role="meter"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.round(utilization * 100)}
      >
        <div
          className={cn(
            "h-2 rounded-full",
            over ? "bg-status-warning" : "bg-primary",
          )}
          style={{ width: `${pct}%` }}
        />
        <div
          className="absolute -top-1 h-4 w-px bg-foreground/60"
          style={{ left: `${WARN_UTILIZATION * 100}%` }}
          aria-hidden
        />
      </div>
      <div className="relative h-4 text-[10px] text-muted-foreground tabular-nums" aria-hidden>
        {UTILIZATION_TICKS.map((tick) => (
          <span
            key={tick}
            className={cn(
              "absolute top-0",
              tick === 0 ? "left-0" : tick === 100 ? "right-0" : "-translate-x-1/2",
            )}
            style={tick === 0 || tick === 100 ? undefined : { left: `${tick}%` }}
          >
            {tick} %
          </span>
        ))}
        <span
          className="absolute top-0 -translate-x-1/2 font-semibold text-foreground"
          style={{ left: `${warnPct}%` }}
        >
          {warnPct} %
        </span>
      </div>
    </div>
  );
}

// MinuteChart: the busiest second of each minute of the hour, as bars, on a
// runner axis, with the runners as a dashed line. A bar past 70 % of the
// runners is drawn as a warning; a bar above the line queues checks. With no
// reported runners (capacity 0) there is no line and nothing to compare with.
function MinuteChart({ peaks, capacity }: { peaks: number[]; capacity: number }) {
  const { t } = useTranslation(["server"]);
  const ticks = axisTicks(Math.max(capacity, ...peaks, 1));
  const top = ticks[ticks.length - 1];
  const linePct = (capacity / top) * 100;

  return (
    <div className="space-y-2">
      <h3 className="text-sm font-semibold">{t("server:capacity.overHour")}</h3>
      <p className="text-xs text-muted-foreground">{t("server:capacity.overHourHelp")}</p>
      <div className="flex gap-2">
        <div
          className="relative h-24 w-6 shrink-0 text-right text-[10px] text-muted-foreground tabular-nums"
          aria-hidden
        >
          {ticks.map((tick) => (
            <span
              key={tick}
              className="absolute right-0 translate-y-1/2 leading-none"
              style={{ bottom: `${(tick / top) * 100}%` }}
            >
              {tick}
            </span>
          ))}
        </div>
        <div className="min-w-0 flex-1 space-y-1">
          <div
            className="relative flex h-24 items-end gap-px border-b border-l"
            role="img"
            aria-label={t("server:capacity.overHour")}
          >
            {ticks.slice(1).map((tick) => (
              <div
                key={tick}
                className="pointer-events-none absolute inset-x-0 border-t border-border/50"
                style={{ bottom: `${(tick / top) * 100}%` }}
                aria-hidden
              />
            ))}
            {peaks.map((peak, minute) => (
              <div
                key={minute}
                className={cn(
                  "relative flex-1 rounded-t-sm",
                  capacity > 0 && peak > WARN_UTILIZATION * capacity
                    ? "bg-status-warning"
                    : "bg-primary/70",
                )}
                style={{ height: `${(peak / top) * 100}%` }}
                title={t("server:capacity.minuteLoad", {
                  minute: String(minute).padStart(2, "0"),
                  load: peak.toFixed(1),
                })}
              />
            ))}
            {capacity > 0 && (
              <div
                className="pointer-events-none absolute inset-x-0 border-t border-dashed border-foreground/60"
                style={{ bottom: `${linePct}%` }}
                aria-hidden
              />
            )}
          </div>
          <div className="flex justify-between text-xs text-muted-foreground tabular-nums">
            <span>:00</span>
            <span>:30</span>
            <span>:59</span>
          </div>
        </div>
      </div>
    </div>
  );
}
