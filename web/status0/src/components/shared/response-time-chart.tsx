import { useTranslation } from "react-i18next";
import type { TFunction } from "i18next";
import {
  ResponsiveContainer,
  AreaChart,
  Area,
  XAxis,
  YAxis,
  Tooltip,
} from "recharts";
import type {
  AvailabilityStatus,
  AvailabilityThresholds,
  ResponseTimePoint,
  ResponseTimeSeries,
} from "@/api/hooks";
import {
  buildCombinedRows,
  expandTimeGaps,
  pointKey,
  statusFieldKey,
  type CombinedRow,
} from "@/lib/response-time-rollup";
import { computeTimeAxis, formatAxisTick } from "@/lib/chart-axis";
import {
  availabilityFill,
  classifyAvailabilityCounts,
  formatAvailabilityPct,
} from "@/lib/availability-status";
import { displayLocale } from "@/lib/display-locale";
import { regionDisplay } from "@/lib/region-display";

// Height of the plot area. Shared with ResponseTimeChartPlaceholder.
const PLOT_HEIGHT_PX = 100;

function formatDuration(ms: number) {
  if (ms >= 1000) {
    return `${(ms / 1000).toFixed(2)}s`;
  }
  return `${Math.round(ms)}ms`;
}

// The visually hidden data tables mirror the chart's own buckets, but a long
// window can mean hundreds of points — too many rows to pour into the
// accessibility tree. Both tables are therefore bounded to MAX_TABLE_ROWS by
// merging consecutive buckets: response times average/peak within the group,
// availability sums the probe counts and keeps the worst status. Below the
// bound every row is preserved as-is.
const MAX_TABLE_ROWS = 96;

/** Splits `count` indices into consecutive groups, at most `maxGroups` of
 * them. Each group is a list of indices into the source rows. */
function consecutiveGroups(count: number, maxGroups: number): number[][] {
  if (count === 0) return [];
  if (count <= maxGroups) {
    return Array.from({ length: count }, (_, i) => [i]);
  }
  const size = Math.ceil(count / maxGroups);
  const groups: number[][] = [];
  for (let start = 0; start < count; start += size) {
    groups.push(
      Array.from(
        { length: Math.min(size, count - start) },
        (_, i) => start + i,
      ),
    );
  }
  return groups;
}

function mean(values: number[]): number | undefined {
  if (values.length === 0) return undefined;
  return values.reduce((sum, v) => sum + v, 0) / values.length;
}

function max(values: number[]): number | undefined {
  if (values.length === 0) return undefined;
  return Math.max(...values);
}

function formatStamp(time: string, locale: string): string {
  const when = new Date(time);
  return `${when.toLocaleDateString(locale, { month: "short", day: "numeric" })} ${when.toLocaleTimeString(locale, { hour: "numeric", minute: "2-digit" })}`;
}

/** The spoken form of an availability status, using the same words the rest
 * of the page uses (badges, strip titles, availability bar). */
function availabilityStatusWord(
  status: AvailabilityStatus,
  t: (key: string) => string,
): string {
  switch (status) {
    case "up":
      return t("status.up");
    case "down":
      return t("status.down");
    case "degraded":
      return t("degraded");
    case "maintenance":
      return t("scheduledMaintenance");
    default:
      return t("noData");
  }
}

// Worst-first ranking for merging availability cells: a merged bucket must
// report the least favourable state it contains (a window holding an outage is
// not "up" because most of it was).
const AVAILABILITY_SEVERITY: Record<AvailabilityStatus, number> = {
  noData: 0,
  up: 1,
  maintenance: 2,
  degraded: 3,
  down: 4,
};

interface ResponseTableRow {
  time: string;
  avg?: number;
  max?: number;
}

interface AvailabilityTableRow {
  time: string;
  status: AvailabilityStatus;
  up: number;
  total: number;
  pct?: number;
}

function downsampleResponseRows(rows: ResponseTableRow[]): ResponseTableRow[] {
  if (rows.length <= MAX_TABLE_ROWS) return rows;
  return consecutiveGroups(rows.length, MAX_TABLE_ROWS).map((group) => ({
    time: rows[group[0]].time,
    avg: mean(
      group.map((i) => rows[i].avg).filter((v): v is number => v != null),
    ),
    max: max(
      group.map((i) => rows[i].max).filter((v): v is number => v != null),
    ),
  }));
}

function downsampleAvailabilityRows(
  rows: AvailabilityTableRow[],
): AvailabilityTableRow[] {
  if (rows.length <= MAX_TABLE_ROWS) return rows;
  return consecutiveGroups(rows.length, MAX_TABLE_ROWS).map((group) => {
    const merged = group.reduce(
      (acc, i) => {
        acc.up += rows[i].up;
        acc.total += rows[i].total;
        if (
          AVAILABILITY_SEVERITY[rows[i].status] >
          AVAILABILITY_SEVERITY[acc.status]
        ) {
          acc.status = rows[i].status;
        }
        return acc;
      },
      {
        time: rows[group[0]].time,
        status: "noData" as AvailabilityStatus,
        up: 0,
        total: 0,
      },
    );
    return {
      ...merged,
      pct: merged.total > 0 ? (merged.up / merged.total) * 100 : undefined,
    };
  });
}

// Themed via the same `--status-*` CSS custom properties as statusStyle()
// (lib/status-style.ts) and badge.tsx, rather than hardcoded hex — those are
// the only two failure tones the rest of the app uses (error/destructive red,
// warning amber), so this collapses to the same two colors instead of
// inventing a third that has no dark-mode value and no badge equivalent.
function statusColor(status?: string) {
  switch (status) {
    case "down":
    case "error":
      return "var(--status-error)";
    case "timeout":
    case "warning":
    case "degraded":
      // "up, but something to report" / aggregated rollup — amber, neutral.
      return "var(--status-warning)";
    default:
      return "transparent";
  }
}

function CustomTooltip({
  active,
  payload,
}: {
  active?: boolean;
  payload?: Array<{ payload: ResponseTimePoint }>;
}) {
  const { t, i18n } = useTranslation();
  if (!active || !payload?.length) return null;
  const data = payload[0].payload;
  const date = new Date(data.time);
  const statusLabel =
    data.status && data.status !== "up"
      ? t(`status.${data.status}`, { defaultValue: data.status })
      : null;
  return (
    <div className="rounded-md border bg-background px-3 py-2 text-sm shadow-md">
      <p className="font-medium">
        {date.toLocaleDateString(displayLocale(i18n), {
          month: "short",
          day: "numeric",
        })}{" "}
        {date.toLocaleTimeString(displayLocale(i18n), {
          hour: "numeric",
          minute: "2-digit",
        })}
      </p>
      {data.durationP95 != null ? (
        <p className="text-xs text-muted-foreground">
          {formatDuration(data.durationP95)}
        </p>
      ) : (
        <p className="text-xs text-muted-foreground">{t("noData")}</p>
      )}
      {statusLabel && (
        <p
          className="mt-1 text-xs font-medium"
          style={{ color: statusColor(data.status) }}
        >
          {statusLabel}
        </p>
      )}
    </div>
  );
}

// connectNulls={false} is deliberate — a gap in the data must read as a gap,
// not as a straight line across an outage. Its cost is that a sample whose
// neighbours are both null draws no line segment and so renders as nothing at
// all. Recharts has no "dot only where the line can't reach" mode, so decide
// per point: an isolated sample gets a dot, everything else stays clean.
interface DotRenderProps {
  cx?: number;
  cy?: number;
  index?: number;
  // recharts types this as React.Key | null; it is only forwarded, never read.
  key?: React.Key | null;
}

function isolatedDot(rows: readonly unknown[], key: string, color: string) {
  const hasValue = (index: number) =>
    (rows[index] as Record<string, unknown> | undefined)?.[key] != null;

  return function IsolatedDot(props: DotRenderProps) {
    const { cx, cy, index } = props;
    const i = index ?? -1;
    const isolated =
      cx != null &&
      cy != null &&
      hasValue(i) &&
      !hasValue(i - 1) &&
      !hasValue(i + 1);
    // An empty <g>, not null: recharts expects an element back from a dot
    // renderer.
    if (!isolated) return <g key={props.key} />;
    return (
      <circle
        key={props.key}
        cx={cx}
        cy={cy}
        r={2}
        fill={color}
        stroke="none"
      />
    );
  };
}

// Stable per-series chart color, cycling through the shared 5-color chart
// palette (same tokens dash0's response-time chart uses) in series order —
// the backend already returns series sorted by region, so this order is
// stable across renders/reloads.
function seriesColor(index: number): string {
  return `var(--chart-${(index % 5) + 1})`;
}

/** One cell of the availability strip drawn under the chart. */
interface AvailabilityCell {
  time: string;
  status: AvailabilityStatus;
  up: number;
  total: number;
  pct?: number;
}

/**
 * The colour-banded availability strip under the response-time chart.
 *
 * One cell per CHART POINT — which is why it is aligned to the chart's own time
 * slots with nothing left to reconcile: the point IS the slot (spec
 * 2026-08-26-10 phase 2). It replaces the old incident strip, which was drawn
 * from the probe's raw outcome and so answered "was it down" but never "how
 * much". The `ml-[50px] mr-[4px]` inset matches the chart's YAxis width and its
 * right margin, so a cell sits under the slice of the plot it describes.
 *
 * Each cell's flex weight is its slot's DURATION (spec 2026-09-21-03 B.4):
 * time to the next cell's start, and the last cell reuses the previous gap —
 * the chart is a real time axis now, so a uniform flex-1 would give six weeks
 * of dead region and sixteen minutes of live one the same width.
 *
 * Colours come from the shared availability vocabulary, so this strip and the
 * availability bar above it can never paint the same numbers differently.
 */
function AvailabilityStrip({
  cells,
  locale,
  noDataLabel,
  maintenanceLabel,
  testId,
  ariaLabel,
}: {
  cells: AvailabilityCell[];
  locale: string;
  noDataLabel: string;
  maintenanceLabel: string;
  testId: string;
  /** Translated summary for the whole strip. The cells themselves stay
   * `title`-only for mouse users; screen readers get this summary plus the
   * per-bucket rows of the sr-only availability table. */
  ariaLabel: string;
}) {
  if (cells.length === 0) return null;

  const starts = cells.map((cell) => Date.parse(cell.time));

  const weight = (index: number): number => {
    const next = starts[index + 1];
    if (Number.isFinite(next) && next > starts[index]) {
      return next - starts[index];
    }
    const previous = starts[index - 1];
    if (Number.isFinite(previous) && starts[index] > previous) {
      return starts[index] - previous;
    }
    return 1;
  };

  return (
    <div
      className="ml-[50px] mr-[4px] mt-1 flex h-1.5 w-auto overflow-hidden rounded-sm"
      data-testid={testId}
      role="img"
      aria-label={ariaLabel}
    >
      {cells.map((cell, index) => {
        const { fill, opacity } = availabilityFill(cell.status);
        const when = new Date(cell.time);
        const pctLabel = formatAvailabilityPct(cell.pct) ?? noDataLabel;
        const stamp = `${when.toLocaleDateString(locale, {
          month: "short",
          day: "numeric",
        })} ${when.toLocaleTimeString(locale, {
          hour: "numeric",
          minute: "2-digit",
        })}`;

        return (
          <div
            key={`${cell.time}-${index}`}
            style={{ backgroundColor: fill, opacity, flex: weight(index) }}
            data-status={cell.status}
            title={
              cell.status === "maintenance"
                ? `${stamp} — ${maintenanceLabel}`
                : cell.total > 0
                  ? `${stamp} — ${pctLabel} (${cell.up}/${cell.total})`
                  : `${stamp} — ${noDataLabel}`
            }
          />
        );
      })}
    </div>
  );
}

function periodLabelFor(spanMs: number, t: TFunction): string {
  const hours = spanMs / 3_600_000;
  if (hours >= 48) {
    return t("daysShort", { count: Math.round(spanMs / 86_400_000) });
  }
  return t("hoursShort", { count: Math.max(1, Math.round(hours)) });
}

/**
 * The chart's non-visual equivalent: two always-rendered sr-only tables
 * (response times, availability strip buckets) so screen readers get every
 * value the pointer-only tooltips expose. The chart wrapper itself carries the
 * `role="img"` summary label; Recharts does not forward arbitrary attributes
 * onto the svg it generates, so the role and label live on a containing div
 * rendered inline by each branch.
 */
function ChartAccessibleAlternative({
  responseRows,
  availabilityRows,
  locale,
}: {
  responseRows: ResponseTableRow[];
  availabilityRows: AvailabilityTableRow[];
  locale: string;
}) {
  const { t } = useTranslation();
  const noData = t("noData");

  return (
    <>
      <table className="sr-only" data-testid="response-time-data-table">
        <caption>{t("responseTimeHistoryCaption")}</caption>
        <thead>
          <tr>
            <th scope="col">{t("responseTimeTableTimestamp")}</th>
            <th scope="col">{t("responseTimeTableAvg")}</th>
            <th scope="col">{t("responseTimeTableMax")}</th>
          </tr>
        </thead>
        <tbody>
          {responseRows.map((row, index) => (
            <tr key={`${row.time}-${index}`}>
              <td>{formatStamp(row.time, locale)}</td>
              <td>{row.avg != null ? formatDuration(row.avg) : noData}</td>
              <td>{row.max != null ? formatDuration(row.max) : noData}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <table className="sr-only" data-testid="response-time-availability-table">
        <caption>{t("responseTimeAvailabilityCaption")}</caption>
        <thead>
          <tr>
            <th scope="col">{t("responseTimeTableTimestamp")}</th>
            <th scope="col">{t("availabilityTableStatus")}</th>
            <th scope="col">{t("availabilityTablePct")}</th>
            <th scope="col">{t("availabilityTableProbes")}</th>
          </tr>
        </thead>
        <tbody>
          {availabilityRows.length === 0 ? (
            <tr>
              <td colSpan={4}>{noData}</td>
            </tr>
          ) : (
            availabilityRows.map((row, index) => (
              <tr key={`${row.time}-${index}`}>
                <td>{formatStamp(row.time, locale)}</td>
                <td>{availabilityStatusWord(row.status, t)}</td>
                <td>{formatAvailabilityPct(row.pct) ?? noData}</td>
                <td>{row.total > 0 ? `${row.up}/${row.total}` : noData}</td>
              </tr>
            ))
          )}
        </tbody>
      </table>
    </>
  );
}

interface ResponseTimeChartProps {
  series: ResponseTimeSeries[];
  /** The page's resolved availability thresholds. Only the multi-region path
   * needs them (it classifies a client-merged slot); the single-region path
   * uses the server's own per-point classification. */
  thresholds?: AvailabilityThresholds;
}

export function ResponseTimeChart({
  series,
  thresholds,
}: ResponseTimeChartProps) {
  const { t, i18n } = useTranslation();

  const isMultiSeries = series.length > 1;

  if (!isMultiSeries) {
    // Each row carries an epoch-ms `ts` so the axis is a real time axis (spec
    // 2026-09-21-03 B.1/B.2). Gap rows break the line wherever the series was
    // silent for several sampling intervals — connectNulls={false} only
    // breaks at null rows, and a silent stretch contributes none itself.
    const data = expandTimeGaps(
      (series[0]?.points ?? []).map((point) => ({
        ...point,
        ts: Date.parse(point.time),
      })),
      (time): ResponseTimePoint & { ts: number } => ({
        time,
        ts: Date.parse(time),
      }),
    );
    const hasData = data.some((d) => d.durationP95 != null);
    if (!hasData) return null;

    const axis = computeTimeAxis(data.map((d) => d.ts));
    const spanMs = axis.domain[1] - axis.domain[0];

    // The server already classified each point against the page's thresholds,
    // so the single-region strip renders exactly what it was told — no client
    // availability math at all.
    const singleSeriesCells: AvailabilityCell[] = data.map((point) => ({
      time: point.time,
      status: point.availabilityStatus ?? "noData",
      up: point.successfulChecks ?? 0,
      total: point.totalChecks ?? 0,
      pct: point.availabilityPct,
    }));

    // Summary and sr-only table inputs are derived from the same rows the
    // chart draws, so the spoken summary can never disagree with the picture.
    const values = data
      .map((d) => d.durationP95)
      .filter((v): v is number => v != null);
    const summaryAvg = mean(values);
    const summaryMax = max(values);
    const responseRows = downsampleResponseRows(
      data.map((point) => ({
        time: point.time,
        avg: point.durationP95,
        max: point.durationP95,
      })),
    );
    const availabilityRows = downsampleAvailabilityRows(singleSeriesCells);
    const period = periodLabelFor(spanMs, t);
    const probes = singleSeriesCells.reduce(
      (acc, cell) => ({ up: acc.up + cell.up, total: acc.total + cell.total }),
      { up: 0, total: 0 },
    );
    const stripLabel = t("availabilityStripSummary", {
      period,
      pct:
        probes.total > 0
          ? (formatAvailabilityPct((probes.up / probes.total) * 100) ??
            t("noData"))
          : t("noData"),
    });

    return (
      <div className="mt-3" data-testid="response-time-chart">
        <p className="mb-1 text-xs text-muted-foreground">
          {t("responseTime")}
        </p>
        <div
          role="img"
          aria-label={t("responseTimeSummary", {
            period,
            avg: summaryAvg != null ? formatDuration(summaryAvg) : t("noData"),
            max: summaryMax != null ? formatDuration(summaryMax) : t("noData"),
          })}
        >
          <ResponsiveContainer width="100%" height={PLOT_HEIGHT_PX}>
            <AreaChart
              data={data}
              margin={{ top: 4, right: 4, bottom: 0, left: 4 }}
            >
              <defs>
                <linearGradient id="colorP95" x1="0" y1="0" x2="0" y2="1">
                  <stop
                    offset="5%"
                    stopColor="var(--primary)"
                    stopOpacity={0.3}
                  />
                  <stop
                    offset="95%"
                    stopColor="var(--primary)"
                    stopOpacity={0.05}
                  />
                </linearGradient>
              </defs>
              <XAxis
                dataKey="ts"
                type="number"
                scale="time"
                domain={axis.domain}
                ticks={axis.ticks}
                tickFormatter={(v) =>
                  formatAxisTick(Number(v), spanMs, displayLocale(i18n))
                }
                tick={{ fontSize: 10 }}
                tickLine={false}
                axisLine={false}
              />
              <YAxis
                tickFormatter={formatDuration}
                tick={{ fontSize: 10 }}
                tickLine={false}
                axisLine={false}
                width={50}
              />
              <Tooltip content={<CustomTooltip />} />
              <Area
                type="monotone"
                dataKey="durationP95"
                stroke="var(--primary)"
                strokeWidth={1.5}
                fill="url(#colorP95)"
                connectNulls={false}
                dot={isolatedDot(data, "durationP95", "var(--primary)")}
              />
            </AreaChart>
          </ResponsiveContainer>
        </div>
        <AvailabilityStrip
          cells={singleSeriesCells}
          locale={displayLocale(i18n)}
          noDataLabel={t("noData")}
          maintenanceLabel={t("scheduledMaintenance")}
          testId="response-time-chart-availability-strip"
          ariaLabel={stripLabel}
        />
        <ChartAccessibleAlternative
          responseRows={responseRows}
          availabilityRows={availabilityRows}
          locale={displayLocale(i18n)}
        />
      </div>
    );
  }

  // Multi-series ("several regions") path below.
  const rows = buildCombinedRows(series);
  const hasData = rows.some((row) =>
    series.some((_, index) => row[pointKey(index)] != null),
  );
  if (!hasData) return null;

  // Each merged row carries an epoch-ms `ts` for the numeric axis (spec
  // 2026-09-21-03 B.1/B.2), and silent stretches become explicit null rows so
  // connectNulls={false} keeps rendering them as gaps.
  const chartRows = expandTimeGaps(
    rows.map((row) => ({ ...row, ts: Date.parse(row.time) })),
    (time): CombinedRow & { ts: number } => ({
      time,
      ts: Date.parse(time),
    }),
  );

  const axis = computeTimeAxis(
    chartRows.map((row) => row.ts).filter(Number.isFinite),
  );
  const spanMs = axis.domain[1] - axis.domain[0];

  // Several regions land in one slot, so the merged cell has to be classified
  // here — over the SUMMED up/total (buildCombinedRows), never over an average
  // of the regions' percentages, which is the same rule the server applies when
  // it buckets "all regions".
  const upThreshold = thresholds?.thresholdUp;
  const degradedThreshold = thresholds?.thresholdDegraded;
  const multiSeriesCells: AvailabilityCell[] = chartRows.map((row) => {
    const up = (row.availUp as number | undefined) ?? 0;
    const total = (row.availTotal as number | undefined) ?? 0;
    return {
      time: row.time,
      status: classifyAvailabilityCounts(
        up,
        total,
        upThreshold,
        degradedThreshold,
        (row.availMaint as number | undefined) ?? 0,
        (row.availMaintFailures as number | undefined) ?? 0,
      ),
      up,
      total,
      pct: total > 0 ? (up / total) * 100 : undefined,
    };
  });

  const regionLabel = (series: ResponseTimeSeries) =>
    regionDisplay(
      series,
      t("unknownRegion", { defaultValue: "Unknown region" }),
    );

  // Summary and sr-only table inputs, same rule as the single-region path:
  // derived from the rows the chart actually draws. A merged slot's average
  // spans the regions that reported in it; a gap row stays empty in the table.
  const multiValues = chartRows.flatMap((row) =>
    series
      .map(
        (_, index) =>
          (row as Record<string, unknown>)[pointKey(index)] as
            | number
            | undefined,
      )
      .filter((v): v is number => v != null),
  );
  const summaryAvg = mean(multiValues);
  const summaryMax = max(multiValues);
  const responseRows = downsampleResponseRows(
    chartRows.map((row) => {
      const values = series
        .map(
          (_, index) =>
            (row as Record<string, unknown>)[pointKey(index)] as
              | number
              | undefined,
        )
        .filter((v): v is number => v != null);
      return {
        time: row.time,
        avg: mean(values),
        max: max(values),
      };
    }),
  );
  const availabilityRows = downsampleAvailabilityRows(multiSeriesCells);
  const period = periodLabelFor(spanMs, t);
  const probes = multiSeriesCells.reduce(
    (acc, cell) => ({ up: acc.up + cell.up, total: acc.total + cell.total }),
    { up: 0, total: 0 },
  );
  const stripLabel = t("availabilityStripSummary", {
    period,
    pct:
      probes.total > 0
        ? (formatAvailabilityPct((probes.up / probes.total) * 100) ??
          t("noData"))
        : t("noData"),
  });

  return (
    <div className="mt-3" data-testid="response-time-chart">
      <p className="mb-1 text-xs text-muted-foreground">{t("responseTime")}</p>
      <ChartLegend series={series} />
      <div
        role="img"
        aria-label={t("responseTimeSummary", {
          period,
          avg: summaryAvg != null ? formatDuration(summaryAvg) : t("noData"),
          max: summaryMax != null ? formatDuration(summaryMax) : t("noData"),
        })}
      >
        <ResponsiveContainer width="100%" height={PLOT_HEIGHT_PX}>
          <AreaChart
            data={chartRows}
            margin={{ top: 4, right: 4, bottom: 0, left: 4 }}
          >
            <defs>
              {series.map((_, index) => (
                <linearGradient
                  key={index}
                  id={`colorRegion${index}`}
                  x1="0"
                  y1="0"
                  x2="0"
                  y2="1"
                >
                  <stop
                    offset="5%"
                    stopColor={seriesColor(index)}
                    stopOpacity={0.3}
                  />
                  <stop
                    offset="95%"
                    stopColor={seriesColor(index)}
                    stopOpacity={0.05}
                  />
                </linearGradient>
              ))}
            </defs>
            <XAxis
              dataKey="ts"
              type="number"
              scale="time"
              domain={axis.domain}
              ticks={axis.ticks}
              tickFormatter={(v) =>
                formatAxisTick(Number(v), spanMs, displayLocale(i18n))
              }
              tick={{ fontSize: 10 }}
              tickLine={false}
              axisLine={false}
            />
            <YAxis
              tickFormatter={formatDuration}
              tick={{ fontSize: 10 }}
              tickLine={false}
              axisLine={false}
              width={50}
            />
            <Tooltip
              content={({ active, payload }) => {
                if (!active || !payload?.length) return null;
                const row = payload[0]?.payload as CombinedRow | undefined;
                if (!row) return null;
                const date = new Date(row.time);
                return (
                  <div className="rounded-md border bg-background px-3 py-2 text-sm shadow-md">
                    <p className="font-medium">
                      {date.toLocaleDateString(displayLocale(i18n), {
                        month: "short",
                        day: "numeric",
                      })}{" "}
                      {date.toLocaleTimeString(displayLocale(i18n), {
                        hour: "numeric",
                        minute: "2-digit",
                      })}
                    </p>
                    {series.map((s, index) => {
                      const value = row[pointKey(index)];
                      if (value == null) return null;
                      const status = row[statusFieldKey(index)] as
                        | string
                        | undefined;
                      return (
                        <div
                          key={index}
                          className="mt-1 flex items-center gap-1.5 text-xs"
                        >
                          <span
                            className="inline-block h-2 w-2 shrink-0 rounded-sm"
                            style={{ backgroundColor: seriesColor(index) }}
                            aria-hidden="true"
                          />
                          <span
                            className="text-muted-foreground"
                            translate="no"
                          >
                            {regionLabel(s)}
                          </span>
                          <span>{formatDuration(value as number)}</span>
                          {status && status !== "up" && (
                            <span
                              className="font-medium"
                              style={{ color: statusColor(status) }}
                            >
                              {t(`status.${status}`, { defaultValue: status })}
                            </span>
                          )}
                        </div>
                      );
                    })}
                  </div>
                );
              }}
            />
            {series.map((_, index) => (
              <Area
                key={index}
                type="monotone"
                dataKey={pointKey(index)}
                stroke={seriesColor(index)}
                strokeWidth={1.5}
                fill={`url(#colorRegion${index})`}
                connectNulls={false}
                dot={isolatedDot(
                  chartRows,
                  pointKey(index),
                  seriesColor(index),
                )}
              />
            ))}
          </AreaChart>
        </ResponsiveContainer>
      </div>
      <AvailabilityStrip
        cells={multiSeriesCells}
        locale={displayLocale(i18n)}
        noDataLabel={t("noData")}
        maintenanceLabel={t("scheduledMaintenance")}
        testId="response-time-chart-availability-strip"
        ariaLabel={stripLabel}
      />
      <ChartAccessibleAlternative
        responseRows={responseRows}
        availabilityRows={availabilityRows}
        locale={displayLocale(i18n)}
      />
    </div>
  );
}

// The region legend of a multi-region chart. Shared with
// ResponseTimeChartPlaceholder, which reserves it as soon as the series are
// known.
function ChartLegend({
  series,
  testIds = true,
}: {
  series: ResponseTimeSeries[];
  testIds?: boolean;
}) {
  const { t } = useTranslation();

  return (
    <div
      className="mb-1.5 flex flex-wrap items-center gap-x-3 gap-y-1"
      data-testid={testIds ? "response-time-chart-legend" : undefined}
    >
      {series.map((s, index) => (
        <span
          key={s.region ?? index}
          className="flex items-center gap-1 text-[11px] text-muted-foreground"
          data-testid={testIds ? "response-time-chart-legend-item" : undefined}
        >
          <span
            className="inline-block h-2 w-2 shrink-0 rounded-sm"
            style={{ backgroundColor: seriesColor(index) }}
            aria-hidden="true"
          />
          <span translate="no">
            {regionDisplay(
              s,
              t("unknownRegion", { defaultValue: "Unknown region" }),
            )}
          </span>
        </span>
      ))}
    </div>
  );
}

/**
 * Holds ResponseTimeChart's space, blank: while the response-time stage is in
 * flight, and while a loaded chart waits to scroll near the viewport. The same
 * boxes as the real chart (label, legend when there are several regions, plot,
 * availability strip) under `invisible`, so nothing moves when the chart
 * replaces it.
 *
 * Before the stage lands the region count is unknown, so it assumes one
 * region, which is the common case; a multi-region chart then adds its legend.
 */
export function ResponseTimeChartPlaceholder({
  series,
}: {
  series?: ResponseTimeSeries[];
}) {
  const { t } = useTranslation();

  return (
    <div
      className="invisible mt-3"
      data-testid="response-time-placeholder"
      aria-hidden="true"
    >
      <p className="mb-1 text-xs">{t("responseTime")}</p>
      {series && series.length > 1 && (
        <ChartLegend series={series} testIds={false} />
      )}
      <div style={{ height: PLOT_HEIGHT_PX }} />
      <div className="mt-1 h-1.5" />
    </div>
  );
}
