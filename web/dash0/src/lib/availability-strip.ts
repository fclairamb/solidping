/**
 * Bucket geometry for the chart's availability strip.
 *
 * The rules here are the spec's, not judgment calls (spec 2026-08-26-10,
 * "Resolved open questions"): day → 1h (24 cells), week → 6h (28 cells),
 * month → 1d (~30 cells), and a drag-zoom span → the smallest hour-multiple
 * keeping the cell count at or below 60. The **1-hour floor holds in every
 * case** — below an hour a percentage is noise, because a 5-minute slice of a
 * 1-minute check quantizes to 0/20/40/…% and the cell colour swings on one probe.
 */

import type { TimeRange } from "./chart-window";

export const ONE_HOUR_SECONDS = 3600;

/**
 * Below this span the strip is NOT rendered at all: the chart header shows a
 * single window-availability figure instead. A one-cell-wide strip reads as a
 * broken 24-cell strip, and putting the fallback in the header means it does not
 * reflow when a drag-zoom crosses the boundary.
 */
export const STRIP_MIN_SPAN_MS = 3 * 60 * 60 * 1000;

/** The cell-count ceiling for a zoom span. */
export const MAX_STRIP_CELLS = 60;

/** Fixed widths for the chart's preset ranges, in seconds. */
const PRESET_BUCKET_SECONDS: Record<TimeRange, number> = {
  // An hour view renders no strip at all; the value is here only so the map is
  // total and a caller that asks anyway gets the floor rather than NaN.
  hour: ONE_HOUR_SECONDS,
  day: ONE_HOUR_SECONDS,
  week: 6 * ONE_HOUR_SECONDS,
  month: 24 * ONE_HOUR_SECONDS,
  year: 7 * 24 * ONE_HOUR_SECONDS,
};

/**
 * The smallest whole-hour multiple that cuts `spanMs` into at most
 * MAX_STRIP_CELLS cells. Always at least one hour.
 */
export function bucketSecondsForSpan(spanMs: number): number {
  if (!Number.isFinite(spanMs) || spanMs <= 0) return ONE_HOUR_SECONDS;
  const hours = Math.ceil(spanMs / 3_600_000 / MAX_STRIP_CELLS);
  return Math.max(1, hours) * ONE_HOUR_SECONDS;
}

/**
 * The strip's bucket width for the current window: the preset width when the
 * chart is showing one of its default ranges, the zoom rule when a drag-zoom is
 * active.
 */
export function stripBucketSeconds(
  timeRange: TimeRange,
  zoomSpanMs?: number,
): number {
  if (zoomSpanMs != null && zoomSpanMs > 0)
    return bucketSecondsForSpan(zoomSpanMs);
  return PRESET_BUCKET_SECONDS[timeRange] ?? ONE_HOUR_SECONDS;
}

/** True when the window is wide enough for a legible multi-cell strip. */
export function shouldRenderStrip(spanMs: number): boolean {
  return Number.isFinite(spanMs) && spanMs >= STRIP_MIN_SPAN_MS;
}

/**
 * The zoom window of a clicked cell: exactly the span its tooltip names, except
 * that the newest cell, still being filled, ends at `nowMs` instead of in the
 * future. Undefined when that leaves nothing to show.
 */
export function cellZoomWindow(
  cell: { periodStart: string; periodEnd: string },
  nowMs: number,
): { from: number; to: number } | undefined {
  const from = Date.parse(cell.periodStart);
  const to = Math.min(Date.parse(cell.periodEnd), nowMs);
  return to > from ? { from, to } : undefined;
}

/**
 * Font size of the chart's axis labels, in pixels. Pass it through the axis
 * `tick` prop: recharts renders tick labels in a layer of their own, outside the
 * axis element, so a `text-xs` class on the axis never reaches them.
 */
export const CHART_TICK_FONT_SIZE = 12;

/**
 * The chart's left gutter in pixels: the `<YAxis>` width, with no `<AreaChart>`
 * left margin. Just wide enough for "500ms" or "100.0s" at CHART_TICK_FONT_SIZE,
 * since on a phone every pixel here is taken from the plot. The strip is inset
 * by the same amount so its cells sit under the plot area.
 */
export const CHART_PLOT_INSET_LEFT = 44;
/** The `<AreaChart>` right margin, and the strip's right inset. */
export const CHART_PLOT_INSET_RIGHT = 5;
