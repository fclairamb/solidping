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
  TARGET_UTILIZATION,
  adviceText,
  capacityRegionLabel,
  formatSecondOfHour,
  peakUtilization,
  usableRunners,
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
            key={region.region}
            sizing={region}
            regions={regionsData?.regions}
          />
        ))
      )}
    </div>
  );
}

function RegionCard({
  sizing,
  regions,
}: {
  sizing: RegionCapacity;
  regions: RegionDefinition[] | undefined;
}) {
  const { t } = useTranslation(["server"]);
  const utilization = peakUtilization(sizing);
  const slug = sizing.region === "" ? "any" : sizing.region;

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
          ? t("server:capacity.ofUsable", { percent: Math.round(utilization * 100) })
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
          <CardTitle>{capacityRegionLabel(t, regions, sizing.region)}</CardTitle>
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

        {utilization !== null && <UtilizationBar utilization={utilization} />}

        {sizing.minutePeaks && sizing.minutePeaks.length > 0 && (
          <MinuteChart peaks={sizing.minutePeaks} usable={usableRunners(sizing)} />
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

// UtilizationBar: the busiest second against the usable runners, with the
// 70 % target the verdict is judged on.
function UtilizationBar({ utilization }: { utilization: number }) {
  const { t } = useTranslation(["server"]);
  const pct = Math.min(100, utilization * 100);
  const over = utilization > TARGET_UTILIZATION;

  return (
    <div className="space-y-1">
      <div className="flex justify-between text-xs text-muted-foreground">
        <span>{t("server:capacity.utilization")}</span>
        <span>{t("server:capacity.target", { percent: TARGET_UTILIZATION * 100 })}</span>
      </div>
      <div
        className="relative h-2 w-full rounded-full bg-muted"
        role="meter"
        aria-label={t("server:capacity.utilization")}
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
          style={{ left: `${TARGET_UTILIZATION * 100}%` }}
          aria-hidden
        />
      </div>
    </div>
  );
}

// MinuteChart: the busiest second of each minute of the hour, as bars, with
// the usable runners as a line. A bar above the line queues checks. With no
// reported runners (usable 0) there is no line and nothing to compare with.
function MinuteChart({ peaks, usable }: { peaks: number[]; usable: number }) {
  const { t } = useTranslation(["server"]);
  const top = Math.max(usable, ...peaks, 1);
  const linePct = (usable / top) * 100;

  return (
    <div className="space-y-2">
      <h3 className="text-sm font-semibold">{t("server:capacity.overHour")}</h3>
      <p className="text-xs text-muted-foreground">{t("server:capacity.overHourHelp")}</p>
      <div
        className="relative flex h-24 items-end gap-px border-b"
        role="img"
        aria-label={t("server:capacity.overHour")}
      >
        {peaks.map((peak, minute) => (
          <div
            key={minute}
            className={cn(
              "flex-1 rounded-t-sm",
              usable > 0 && peak > usable ? "bg-status-warning" : "bg-primary/70",
            )}
            style={{ height: `${(peak / top) * 100}%` }}
            title={t("server:capacity.minuteLoad", {
              minute: String(minute).padStart(2, "0"),
              load: peak.toFixed(1),
            })}
          />
        ))}
        {usable > 0 && (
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
  );
}
