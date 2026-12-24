import { useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { ZoomOut } from "lucide-react";
import {
  Area,
  ComposedChart,
  Line,
  CartesianGrid,
  Legend,
  ReferenceArea,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
  type MouseHandlerDataParam,
} from "recharts";
import { format, startOfMinute } from "date-fns";
import { useDateFnsLocale } from "@/lib/date-locale";

import { useChartWindowResults } from "@/api/hooks";
import {
  chartWindowBounds,
  type TimeRange,
  type ZoomWindow,
} from "@/lib/chart-window";
import { HTTP_TIMING_PHASES } from "@/lib/http-timing";
import { buildTimingSeries, hasTimingData } from "@/lib/http-timing-series";
import { adaptiveFormat, computeTicks } from "@/components/checks/response-time-chart";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { ChartRangeControl } from "@/components/checks/chart-range-control";
import { SegmentedControl } from "@/components/ui/segmented-control";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import {
  Tooltip as UiTooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";

const PHASE_COLORS: Record<string, string> = {
  redirect: "var(--chart-5, #a855f7)",
  dns: "var(--chart-1, #3b82f6)",
  connect: "var(--chart-2, #10b981)",
  tls: "var(--chart-3, #f59e0b)",
  ttfb: "var(--chart-4, #ef4444)",
  download: "var(--chart-6, #64748b)",
};

// Legend and tooltip follow the request order, not Recharts' alphabetical sort.
const PHASE_ORDER: string[] = HTTP_TIMING_PHASES.map(({ id }) => id);

interface TimingChartProps {
  org: string;
  checkUid: string;
  periodMs?: number;
  timeRange: TimeRange;
  // Zoom window shared with the response time chart (graphFrom/graphTo).
  zoomFrom?: number;
  zoomTo?: number;
  // Stretch the x-axis over the whole window (graphFull), as on the response
  // time chart, instead of fitting it to the data.
  fullRange?: boolean;
  // Called on drag-release with the selected window, or with no window to reset.
  onZoomChange?: (from?: number, to?: number) => void;
}

/** A zoom is active only for a well-formed forward window. */
function zoomWindow(from?: number, to?: number): ZoomWindow | undefined {
  return from != null && to != null && to > from ? { from, to } : undefined;
}

/**
 * Stacked areas of the per-bucket HTTP phase averages (spec 2026-10-12-08).
 * Mounted only while the Timing view is selected: it is the one chart that
 * asks for `with=metrics`, so the default response-time plan stays blob-free.
 */
export function TimingChart({
  org,
  checkUid,
  periodMs,
  timeRange,
  zoomFrom,
  zoomTo,
  fullRange = false,
  onZoomChange,
}: TimingChartProps) {
  const { t } = useTranslation("checks");
  const dateLocale = useDateFnsLocale();
  const zoom = zoomWindow(zoomFrom, zoomTo);
  const { data, isLoading, isEmptyPending } = useChartWindowResults(
    org,
    checkUid,
    { timeRange, periodMs, zoom },
    { withMetrics: true },
  );
  // Drag-to-select zoom, same gesture as the response time chart. The refs
  // hold the bounds for the release handler, the state only draws the band.
  const dragStartRef = useRef<number | null>(null);
  const dragEndRef = useRef<number | null>(null);
  const [dragLeft, setDragLeft] = useState<number | null>(null);
  const [dragRight, setDragRight] = useState<number | null>(null);

  const series = useMemo(() => buildTimingSeries(data.data), [data.data]);

  // The x-domain is always the window being shown (the zoom, else the range),
  // exactly like the response time chart, so both views of one window line up.
  const domain = useMemo((): [number, number] => {
    if (zoom) return [zoom.from, zoom.to];
    const { periodStartAfter } = chartWindowBounds(timeRange);
    return [
      new Date(periodStartAfter).getTime(),
      startOfMinute(new Date()).getTime(),
    ];
    // eslint-disable-next-line react-hooks/exhaustive-deps -- zoom is derived from zoomFrom/zoomTo
  }, [timeRange, zoomFrom, zoomTo, data.data]);

  // Stacked phases plus their sum: the sum carries the dots (null in a hole).
  const chartSeries = useMemo(
    () =>
      series.map((p) => {
        const total = hasTimingData(p)
          ? HTTP_TIMING_PHASES.reduce((sum, { id }) => sum + (p[id] ?? 0), 0)
          : null;
        return { ...p, total };
      }),
    [series],
  );
  const coveredCount = chartSeries.filter((p) => p.total != null).length;
  const ticks = useMemo(
    () =>
      computeTicks(
        domain[0],
        domain[1],
        chartSeries.map((p) => ({ ts: p.ts, durationMs: p.total, status: "up" })),
      ),
    [domain, chartSeries],
  );

  if (isLoading || isEmptyPending) {
    return (
      <Skeleton className="h-64 w-full" data-testid="timing-chart-loading" />
    );
  }

  if (series.length === 0) {
    return (
      <div
        className="flex h-64 items-center justify-center text-sm text-muted-foreground"
        data-testid="timing-chart-empty"
      >
        {t("timing.noData")}
      </div>
    );
  }

  const spanMs = domain[1] - domain[0];
  const dotsEnabled = coveredCount <= 150;
  const totalSlots = chartSeries.length;
  const isolated = (ts: number): boolean => {
    const i = chartSeries.findIndex((p) => p.ts === ts);
    return (
      i >= 0 &&
      chartSeries[i - 1]?.total == null &&
      chartSeries[i + 1]?.total == null
    );
  };

  const activeTs = (state: MouseHandlerDataParam): number | null => {
    const ts = Number(state?.activeLabel);
    return Number.isFinite(ts) ? ts : null;
  };
  const handleSelectStart = (state: MouseHandlerDataParam) => {
    const ts = activeTs(state);
    if (ts == null) return;
    dragStartRef.current = ts;
    dragEndRef.current = null;
    setDragLeft(ts);
    setDragRight(null);
  };
  const handleSelectMove = (state: MouseHandlerDataParam) => {
    if (dragStartRef.current == null) return;
    const ts = activeTs(state);
    if (ts == null) return;
    dragEndRef.current = ts;
    setDragRight(ts);
  };
  const handleSelectEnd = () => {
    const start = dragStartRef.current;
    const end = dragEndRef.current;
    dragStartRef.current = null;
    dragEndRef.current = null;
    setDragLeft(null);
    setDragRight(null);
    if (start == null || end == null) return;
    const from = Math.min(start, end);
    const to = Math.max(start, end);
    // A near-zero drag is a click: require 1% of the visible span (floor 1s).
    if (to - from < Math.max(spanMs * 0.01, 1000)) return;
    onZoomChange?.(from, to);
  };

  return (
    <div>
    <div
      className="h-64 w-full select-none"
      data-testid="timing-chart"
      data-full-range={zoom || fullRange ? "true" : "false"}
      // Double-click anywhere on the chart resets an active zoom.
      onDoubleClick={() => {
        if (zoom) onZoomChange?.(undefined, undefined);
      }}
    >
      <ResponsiveContainer width="100%" height="100%">
        <ComposedChart
          data={chartSeries}
          onMouseDown={handleSelectStart}
          onMouseMove={handleSelectMove}
          onMouseUp={handleSelectEnd}
          onMouseLeave={handleSelectEnd}
          onTouchStart={handleSelectStart}
          onTouchMove={handleSelectMove}
          onTouchEnd={handleSelectEnd}
        >
          <CartesianGrid strokeDasharray="3 3" className="stroke-muted" />
          <XAxis
            dataKey="ts"
            type="number"
            scale="time"
            domain={domain}
            allowDataOverflow
            ticks={ticks}
            tickFormatter={(v: number) => adaptiveFormat(v, spanMs, dateLocale)}
            minTickGap={50}
            className="text-xs"
            tick={{ fill: "var(--muted-foreground)" }}
          />
          <YAxis
            unit=" ms"
            width={64}
            className="text-xs"
            tick={{ fill: "var(--muted-foreground)" }}
          />
          <Tooltip
            contentStyle={{
              background: "var(--popover)",
              color: "var(--popover-foreground)",
              border: "1px solid var(--border)",
              borderRadius: "var(--radius-md)",
              fontSize: "0.875rem",
            }}
            labelStyle={{ color: "var(--muted-foreground)" }}
            itemStyle={{ color: "var(--popover-foreground)" }}
            itemSorter={(item) => PHASE_ORDER.indexOf(String(item.dataKey))}
            labelFormatter={(v) => format(new Date(Number(v)), "PPpp", { locale: dateLocale })}
            formatter={(value, name) => [
              `${Math.round(Number(value) * 100) / 100} ms`,
              t(`timing.phase.${String(name)}`),
            ]}
          />
          <Legend
            iconType="square"
            itemSorter={null}
            formatter={(value) => (
              <span className="text-xs text-muted-foreground">
                {t(`timing.phase.${String(value)}`)}
              </span>
            )}
          />
          {HTTP_TIMING_PHASES.map(({ id }) => (
            <Area
              key={id}
              type="monotone"
              dataKey={id}
              name={id}
              stackId="timing"
              stroke={PHASE_COLORS[id]}
              fill={PHASE_COLORS[id]}
              fillOpacity={0.5}
              isAnimationActive={false}
            />
          ))}
          <Line
            dataKey="total"
            stroke="none"
            legendType="none"
            tooltipType="none"
            isAnimationActive={false}
            connectNulls={false}
            activeDot={false}
            dot={(props) => {
              const { cx, cy, payload, key } = props as {
                cx?: number;
                cy?: number;
                payload?: { ts: number; total: number | null };
                key?: React.Key | null;
              };
              const reactKey = key == null ? undefined : (key as React.Key);
              if (cx == null || cy == null || payload?.total == null) {
                return <g key={reactKey} />;
              }
              if (!dotsEnabled && !isolated(payload.ts)) return <g key={reactKey} />;
              return (
                <circle
                  key={reactKey}
                  cx={cx}
                  cy={cy}
                  r={3}
                  fill={PHASE_COLORS.ttfb}
                  data-testid="timing-dot"
                />
              );
            }}
          />
          {dragLeft != null && dragRight != null && (
            <ReferenceArea
              x1={Math.min(dragLeft, dragRight)}
              x2={Math.max(dragLeft, dragRight)}
              fill="var(--primary)"
              fillOpacity={0.12}
              stroke="var(--primary)"
              strokeOpacity={0.4}
            />
          )}
        </ComposedChart>
      </ResponsiveContainer>
    </div>
    {coveredCount < totalSlots && (
      <p
        className="mt-1 text-xs text-muted-foreground"
        data-testid="timing-coverage"
      >
        {t("timing.coverage", { count: coveredCount, total: totalSlots })}
      </p>
    )}
    </div>
  );
}

export type ChartView = "response" | "timing";

interface ChartViewSwitchProps {
  value: ChartView;
  onChange: (view: ChartView) => void;
}

/** The "Response time | Timing" switch shown above the chart of an HTTP check. */
export function ChartViewSwitch({ value, onChange }: ChartViewSwitchProps) {
  const { t } = useTranslation("checks");
  return (
    <SegmentedControl<ChartView>
      value={value}
      onValueChange={onChange}
      aria-label={t("timing.viewLabel")}
      options={[
        {
          value: "response",
          label: t("timing.viewResponse"),
          testId: "chart-view-response",
        },
        {
          value: "timing",
          label: t("timing.viewTiming"),
          testId: "chart-view-timing",
        },
      ]}
    />
  );
}

interface TimingChartCardProps extends TimingChartProps {
  onTimeRangeChange: (range: TimeRange) => void;
  onFullRangeChange?: (fullRange: boolean) => void;
}

/**
 * The Timing view: replaces the response time chart while selected. The
 * "Response time | Timing" switch stays the page-level one above the card.
 */
export function TimingChartCard({
  onTimeRangeChange,
  onFullRangeChange,
  ...chart
}: TimingChartCardProps) {
  const { t } = useTranslation("checks");
  return (
    <Card data-testid="timing-chart-card">
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2">
        <h2 className="font-semibold leading-none tracking-tight">{t("timing.chartTitle")}</h2>
        <div className="flex flex-wrap items-center gap-2 sm:gap-3">
          {zoomWindow(chart.zoomFrom, chart.zoomTo) && (
            <Button
              variant="outline"
              size="sm"
              onClick={() => chart.onZoomChange?.(undefined, undefined)}
              className="gap-1 px-2 text-xs"
              data-testid="timing-chart-reset-zoom"
            >
              <ZoomOut className="h-3.5 w-3.5" />
              <span className="hidden sm:inline">
                {t("detail.chart.resetZoom")}
              </span>
            </Button>
          )}
          <UiTooltip>
            <TooltipTrigger asChild>
              <label className="flex cursor-pointer items-center gap-1.5 text-xs text-muted-foreground">
                <Switch
                  checked={chart.fullRange ?? false}
                  onCheckedChange={(full) => onFullRangeChange?.(full)}
                  className="scale-75"
                  aria-label={t("detail.chart.fullRange")}
                  data-testid="timing-chart-full-range-toggle"
                />
                <span className="hidden sm:inline">
                  {t("detail.chart.fullRange")}
                </span>
              </label>
            </TooltipTrigger>
            <TooltipContent data-testid="timing-chart-full-range-tooltip">
              <p>{t("detail.chart.fullRangeHint")}</p>
            </TooltipContent>
          </UiTooltip>
          <ChartRangeControl
            value={chart.timeRange}
            onChange={onTimeRangeChange}
            testIdPrefix="timing-range"
          />
        </div>
      </CardHeader>
      <CardContent>
        <TimingChart {...chart} />
      </CardContent>
    </Card>
  );
}
