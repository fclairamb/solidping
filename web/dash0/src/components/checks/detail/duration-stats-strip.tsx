import { useTranslation } from "react-i18next";
import type { RegionDefinition } from "@/api/hooks";
import type { TimeRange } from "@/lib/chart-window";
import type { DurationStats } from "@/lib/duration-stats";
import type { DurationTrend } from "@/lib/duration-trend";
import { regionDisplayLabel } from "@/lib/region-label";
import { formatMs } from "@/components/checks/response-time-chart";

/**
 * The response time statistics under the chart (min, avg, max, p95, p50,
 * samples) for the chart's window and region, with the trend of the average
 * against the previous window.
 */
export function DurationStatsStrip({
  durationStats,
  durationTrend,
  timeRange,
  effectiveRegion,
  observedRegionCount,
  regions,
}: {
  durationStats: DurationStats;
  durationTrend: DurationTrend | null;
  timeRange: TimeRange;
  effectiveRegion: string | undefined;
  observedRegionCount: number;
  regions: RegionDefinition[] | undefined;
}) {
  const { t } = useTranslation(["checks", "common"]);

  return (
    <div
      className="mt-3 rounded-md border bg-muted/30 px-3 py-2 text-sm"
      data-testid="results-duration-stats"
    >
      <p className="mb-2 text-xs text-muted-foreground">
        {t("checks:detail.results.stats.window", {
          period: t(
            `checks:detail.results.stats.windowPeriod.${timeRange}`,
          ),
        })}
        {" · "}
        <span data-testid="results-duration-stats-scope">
          {effectiveRegion
            ? t("checks:detail.results.stats.scopeRegion", {
                region: regionDisplayLabel(
                  regions,
                  effectiveRegion,
                ),
              })
            : t("checks:detail.results.stats.scopeAll", {
                count: observedRegionCount,
              })}
        </span>
      </p>
      <dl className="grid grid-cols-3 gap-x-4 gap-y-2 sm:grid-cols-6">
        {[
          ["min", formatMs(durationStats.min)],
          [
            "avg",
            `${durationStats.isEstimate ? "~" : ""}${formatMs(durationStats.avg)}`,
          ],
          ["max", formatMs(durationStats.max)],
          [
            "p95",
            `${durationStats.isEstimate ? "~" : ""}${formatMs(durationStats.p95)}`,
          ],
          [
            "p50",
            durationStats.p50 == null
              ? "–"
              : `${durationStats.isEstimate ? "~" : ""}${formatMs(durationStats.p50)}`,
          ],
          ["samples", String(durationStats.count)],
        ].map(([key, value]) => (
          <div key={key}>
            <dt className="text-xs text-muted-foreground">
              {t(`checks:detail.results.stats.${key}`)}
            </dt>
            <dd
              className="font-medium"
              data-testid={`results-duration-stat-${key}`}
            >
              {value}
              {key === "avg" && durationTrend ? (
                <span
                  data-testid="results-duration-trend"
                  data-direction={durationTrend.direction}
                  className={`ml-1 text-xs font-normal ${
                    durationTrend.direction === "up"
                      ? "text-red-500"
                      : durationTrend.direction === "down"
                        ? "text-green-500"
                        : "text-muted-foreground"
                  }`}
                >
                  {durationTrend.direction === "flat"
                    ? t("checks:detail.results.stats.trendFlat")
                    : t("checks:detail.results.stats.trend", {
                        percent: `${durationTrend.percent > 0 ? "+" : ""}${durationTrend.percent}`,
                      })}
                </span>
              ) : null}
            </dd>
          </div>
        ))}
      </dl>
    </div>
  );
}
