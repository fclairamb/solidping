import { ARCHIVE_MAX_RESULTS } from "@/lib/chart-window";
import { mergeResultTiers, type TierSortableResult } from "@/lib/result-tiers";

/**
 * Refreshing a window of results by fetching only its newest rows.
 *
 * An open check page refreshes its chart windows on every run of the check (a
 * live hint) and slides them every minute. Results are written once, at the end
 * of the window, so what is already held is still right: only the rows since the
 * newest one held have to be read again. The whole window is still reloaded from
 * time to time, for what a delta cannot see: a result recorded late, a bucket
 * recomputed, old rows compacted into a coarser tier.
 */

const MINUTE_MS = 60_000;
const HOUR_MS = 60 * MINUTE_MS;

/** How long a window is refreshed by deltas before it is loaded whole again. */
const FULL_RELOAD_MS = { raw: 10 * MINUTE_MS, rollup: HOUR_MS };

/** How far before the newest row held a delta starts: results of other regions
 * recorded a little late, and the last hourly buckets of a region whose rollup
 * lags behind the others. */
const OVERLAP_MS = { raw: 5 * MINUTE_MS, rollup: 3 * HOUR_MS };

/** The bounds of a fetched window, `[periodStartAfter, periodEndBefore)`. */
export interface ResultWindow {
  periodType?: string;
  periodStartAfter?: string;
  periodEndBefore?: string;
}

/** The rows of a window, as cached. */
export interface LoadedWindow<T> {
  data: T[];
  /** When the rows were last read whole. Absent: unknown, never a base. */
  loadedAt?: number;
}

export interface HeldWindow<T> extends LoadedWindow<T> {
  window: ResultWindow;
  updatedAt: number;
}

export interface DeltaPlan<T> {
  /** Rows kept as they are, all older than `from`. */
  kept: T[];
  /** Rows held that the delta must return again. */
  expected: T[];
  /** Start of the delta, inclusive. */
  from: string;
  loadedAt: number;
}

const tierOf = (window: ResultWindow) =>
  window.periodType === "raw" ? "raw" : "rollup";

const startOf = (row: TierSortableResult) => Date.parse(row.periodStart ?? "");

/** Whether every row of `target` older than the end of `held` is in `held`. */
function covers<T>(held: HeldWindow<T>, target: ResultWindow): boolean {
  const heldStart = Date.parse(held.window.periodStartAfter ?? "");
  const start = Date.parse(target.periodStartAfter ?? "");
  if (!(heldStart <= start)) return false;

  // A list the server cut at its archive limit misses its oldest rows.
  if (heldStart < start && held.data.length >= ARCHIVE_MAX_RESULTS) return false;

  const heldEnd = held.window.periodEndBefore;
  const end = target.periodEndBefore;
  if (!end || !heldEnd) return !end && !heldEnd;

  return Date.parse(heldEnd) <= Date.parse(end);
}

/**
 * Plans the refresh of `target` from the windows already held (the same window,
 * or the same one a minute ago). `undefined`: load it whole.
 */
export function planDelta<T extends TierSortableResult>(
  held: HeldWindow<T>[],
  target: ResultWindow,
  now: number,
): DeltaPlan<T> | undefined {
  const tier = tierOf(target);
  let base: HeldWindow<T> | undefined;
  for (const candidate of held) {
    if (candidate.loadedAt === undefined) continue;
    if (now - candidate.loadedAt >= FULL_RELOAD_MS[tier]) continue;
    if (!covers(candidate, target)) continue;
    if (!base || candidate.updatedAt > base.updatedAt) base = candidate;
  }
  if (base?.loadedAt === undefined) return undefined;

  const start = Date.parse(target.periodStartAfter ?? "");
  const rows = base.data.filter((row) => startOf(row) >= start);
  if (rows.length === 0) return undefined;

  const newest = rows.reduce((max, row) => Math.max(max, startOf(row)), start);
  const from = Math.max(start, newest - OVERLAP_MS[tier]);

  return {
    kept: rows.filter((row) => startOf(row) < from),
    expected: rows.filter((row) => startOf(row) >= from),
    from: new Date(from).toISOString(),
    loadedAt: base.loadedAt,
  };
}

/**
 * The refreshed window, or `undefined` when a row held is gone from the server:
 * the history was reset or the rows were compacted, so none of what is held can
 * be trusted and the window has to be loaded whole.
 */
export function applyDelta<T extends TierSortableResult>(
  plan: DeltaPlan<T>,
  delta: T[],
): LoadedWindow<T> | undefined {
  const returned = new Set(delta.map((row) => row.uid));
  if (plan.expected.some((row) => !returned.has(row.uid))) return undefined;

  return { data: mergeResultTiers([delta, plan.kept]), loadedAt: plan.loadedAt };
}
