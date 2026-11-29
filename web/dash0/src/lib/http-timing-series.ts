import { HTTP_TIMING_PHASES, type HttpTimingPhaseId } from "@/lib/http-timing";

export interface TimingSeriesRow {
  periodStart?: string;
  /** Raw results: "down" marks a failed check. */
  status?: string;
  /** Rollups: a bucket with fewer successes than checks has failures. */
  totalChecks?: number;
  successfulChecks?: number;
  metrics?: Record<string, unknown> | null;
}

export type TimingPoint = { ts: number } & Partial<
  Record<HttpTimingPhaseId, number | null>
>;

/** True when the point carries at least one phase value. */
export function hasTimingData(point: TimingPoint): boolean {
  return HTTP_TIMING_PHASES.some(({ id }) => typeof point[id] === "number");
}

/** A row that is (or, for a rollup, contains) a failed check. */
function hasFailure(row: TimingSeriesRow): boolean {
  if (row.status === "down") return true;
  return (
    typeof row.totalChecks === "number" &&
    typeof row.successfulChecks === "number" &&
    row.successfulChecks < row.totalChecks
  );
}

/** A finished request reports at least its time to first byte and download. */
function hasCompletePhases(metrics: Record<string, unknown>): boolean {
  return ["ttfb", "download"].every((id) => {
    const key = HTTP_TIMING_PHASES.find((p) => p.id === id)?.key ?? id;
    const value = metrics[key];
    return typeof value === "number" && Number.isFinite(value);
  });
}

/**
 * One entry per bucket of the window (every row with a period start), sorted
 * by time. Rows sharing a timestamp (one per region) are averaged per phase
 * over the rows that carry it; a phase no row carries stays undefined (drawn
 * as 0 in a stacked area). A failed row without complete phases is dropped. A bucket with no phase metrics at all gets `null`
 * phases: a hole in the data is a hole in the chart. When no bucket has any
 * timing data the result is empty (the empty state).
 */
export function buildTimingSeries(rows: TimingSeriesRow[]): TimingPoint[] {
  const buckets = new Map<number, Map<HttpTimingPhaseId, number[]>>();
  for (const row of rows) {
    if (!row.periodStart) continue;
    const ts = new Date(row.periodStart).getTime();
    if (!Number.isFinite(ts)) continue;
    let phases = buckets.get(ts);
    if (!phases) {
      phases = new Map();
      buckets.set(ts, phases);
    }
    if (!row.metrics) continue;
    // A failed result without complete phases is a gap, not a partial bar.
    if (hasFailure(row) && !hasCompletePhases(row.metrics)) continue;
    for (const { id, key } of HTTP_TIMING_PHASES) {
      const value = row.metrics[key];
      if (typeof value !== "number" || !Number.isFinite(value)) continue;
      phases.set(id, [...(phases.get(id) ?? []), value]);
    }
  }
  const series = [...buckets.entries()]
    .sort(([a], [b]) => a - b)
    .map(([ts, phases]) => {
      const point: TimingPoint = { ts };
      if (phases.size === 0) {
        for (const { id } of HTTP_TIMING_PHASES) point[id] = null;
        return point;
      }
      for (const [id, values] of phases) {
        point[id] = values.reduce((sum, v) => sum + v, 0) / values.length;
      }
      return point;
    });
  return series.some(hasTimingData) ? series : [];
}
