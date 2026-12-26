import { subDays, subHours, startOfMinute } from "date-fns";

import { mergeResultTiers } from "@/lib/result-tiers";

/** The chart's default time ranges. */
export type TimeRange = "hour" | "day" | "week" | "month" | "year";

/** Fields fetched for the chart window — extended with stored aggregate stats
 * (durationMinMs/MaxMs/AvgMs/P95Ms, totalChecks) so the Recent Results stats
 * strip can compute tier-aware min/avg/max/p95 from this same dataset without
 * an extra HTTP request. Raw rows simply omit the aggregate-only fields. */
export const CHART_WITH_FIELDS =
  "durationMs,region,durationMinMs,durationMaxMs,durationAvgMs,durationP95Ms,durationP50Ms,totalChecks";

/** One tier's fetch parameters. `periodType` is either a rollup list
 * ("hour", "hour,day") or exactly "raw" — **never both**. The two partial
 * indexes on `results` are split on `period_type = 'raw'` vs
 * `period_type != 'raw'`, so a list straddling that split is provably
 * satisfied by neither and can only be answered by a sequential scan of the
 * largest table in the system (spec 2026-08-22-04). */
export interface ChartTierFetch {
  periodStartAfter: string;
  /** Only present when a zoom window is active — maps the URL `graphTo` onto the
   * results endpoint's existing `periodEndBefore` (RFC3339) filter. */
  periodEndBefore?: string;
  periodType: string;
  with: string;
  size: number;
}

/** A drag-selected X (time) zoom window, epoch-ms, `from < to`. */
export interface ZoomWindow {
  from: number;
  to: number;
}

/** The chart's default window start for a range, as RFC3339. */
export function getStartFor(range: TimeRange, nowMs: number = Date.now()): string {
  const now = startOfMinute(new Date(nowMs));
  switch (range) {
    case "hour":
      return subHours(now, 1).toISOString();
    case "day":
      return subHours(now, 24).toISOString();
    case "week":
      return subDays(now, 7).toISOString();
    case "month":
      return subDays(now, 30).toISOString();
    case "year":
      return subDays(now, 365).toISOString();
  }
}

/** Maps a zoom span (ms) onto the equivalent default TimeRange bucket, so the
 * aggregation-tier choice for a zoomed window matches what that span would use
 * as a normal range (a narrow window naturally lands on the finer, less
 * aggregated tiers). */
export function rangeForSpan(spanMs: number): TimeRange {
  const ONE_HOUR = 3_600_000;
  const ONE_DAY = 24 * ONE_HOUR;
  if (spanMs <= ONE_HOUR) return "hour";
  if (spanMs <= ONE_DAY) return "day";
  if (spanMs <= 7 * ONE_DAY) return "week";
  if (spanMs <= 31 * ONE_DAY) return "month";
  return "year";
}

/** Default raw retention (server aggregation.retention_raw = 24 h). */
const RAW_RETENTION_MS = 24 * 3_600_000;

/** The rollup tier list for a window, or "" when raw IS the tier for it (an
 * hour view, or a day view of a check slow enough that raw is already sparse).
 * Exported so a caller can tell "pass 1 has nothing to fetch" from "pass 1
 * returned nothing", which are different situations for the seam.
 * `archived` is true when every rollup row of a past window is archived. */
export function chartRollupTier(
  timeRange: TimeRange,
  periodMs: number | undefined,
  zoom?: ZoomWindow,
  nowMs: number = Date.now(),
  archived = false,
): string {
  const effectiveRange = zoom ? rangeForSpan(zoom.to - zoom.from) : timeRange;
  const denseEnoughForHourly = (periodMs ?? 60_000) < 5 * 60_000;

  // Raw rows are kept RAW_RETENTION_MS (aggregation.retention_raw, default
  // 24 h). A window that starts older than that has no raw rows at all, so for a
  // sparse check (where "raw is the tier") it would come back empty: the
  // previous-window trend of a day view (24-48 h ago) would silently vanish.
  // Fall back to the hourly rollup there. Only a zoom/explicit window can start
  // that far back; a default range always ends at now.
  //
  // Not when the rollup rows of the window are `archived` (spec
  // 2026-11-28-02): the server then serves the raw rows of the window from the
  // archive, so the usual rule applies (raw for an hour, or for a day of a slow
  // check).
  const pastWindow = zoom != null && zoom.from < nowMs - RAW_RETENTION_MS;
  const tier =
    !archived &&
    pastWindow &&
    (effectiveRange === "hour" || effectiveRange === "day")
      ? "hour"
      : effectiveRange === "year"
        ? "hour,day,month"
        : effectiveRange === "month"
          ? "hour,day"
          : effectiveRange === "week"
            ? "hour"
            : effectiveRange === "day" && denseEnoughForHourly
              ? "hour"
              : "";

  // The hourly rollups are compacted in turn into daily ones after
  // aggregation.retention_hour (7 days by default, configurable down to one),
  // and the daily ones into monthly ones after aggregation.retention_day (2
  // months by default): a past window asking for "hour" or "hour,day" comes
  // back empty once its buckets are gone, even though the uptime bar below
  // still shows them. The tiers are disjoint (a compaction deletes its
  // sources), so reading every rollup tier never draws a span twice, and they
  // all stay on the rollup side of the partial index.
  return pastWindow && tier !== "" ? "hour,day,month" : tier;
}

/** The window bounds every tier of a plan shares. */
export function chartWindowBounds(
  timeRange: TimeRange,
  zoom?: ZoomWindow,
  nowMs?: number,
): Pick<ChartTierFetch, "periodStartAfter" | "periodEndBefore"> {
  return zoom
    ? {
        periodStartAfter: new Date(zoom.from).toISOString(),
        periodEndBefore: new Date(zoom.to).toISOString(),
      }
    : { periodStartAfter: getStartFor(timeRange, nowMs) };
}

/** Row shape `seamStartFrom` needs — structural, so this module stays free of
 * an import cycle with `@/api/hooks`. */
export interface SeamAnchorRow {
  periodStart?: string;
  /** A rollup bucket's exclusive upper edge. Present on every aggregated row
   * the API returns (it is a base field, not gated by `with`); absent on raw. */
  periodEnd?: string;
  region?: string;
}

/**
 * Where the raw (pass 2) window starts, given the rollup rows pass 1 returned.
 *
 * Raw retention is 24 h by default, so "raw" is not the current open bucket —
 * it is a full day of samples at the check's period, per region. On a month view
 * that is ~4 320 points fighting for 3 % of the x-axis, five sequential HTTP
 * round-trips, re-fetched every 60 s. Everything older than the newest rollup
 * bucket is already represented at a density the chart can actually draw, so
 * raw is only needed for the SEAM: newest rollup bucket → now
 * (spec 2026-08-22-07 §1).
 *
 * The boundary comes from pass 1's own data rather than a fixed "last hour"
 * constant, and that is the whole point: when the aggregator is lagging the
 * newest rollup is older, the seam widens on its own, and raw fills exactly the
 * span no rollup covers. A constant would silently truncate the chart's
 * right-hand edge in precisely that case.
 *
 * Two deliberate choices:
 *
 * - **Anchored on the bucket's exclusive upper edge (`periodEnd`), falling back
 *   to `periodStart`.** The edge is what makes the two tiers provably disjoint:
 *   every rollup row returned by pass 1 ends at or before it, and the raw query
 *   asks for `period_start >= it`, so no span can be drawn twice. Anchoring on
 *   `periodStart` instead would put the newest closed bucket inside BOTH
 *   windows and rely on the aggregator having already deleted that bucket's raw
 *   rows — true today, but an invariant of a different component, and a
 *   duplicated point at the seam is exactly what spec 2026-08-22-07 forbids.
 *   The fallback keeps a row with no `periodEnd` merely wide, never short.
 * - **Per-region minimum of the per-region maxima.** Rollup rows arrive per
 *   region and regions can lag independently; a global maximum would set the
 *   seam from the healthiest region and leave a lagging one with neither rollup
 *   nor raw over the difference.
 *
 * Returns `undefined` when pass 1 returned no usable rows — a check younger than
 * one rollup bucket has raw and nothing else, so raw must then span the window
 * (up to the bound of `rawSeamStart`) rather than be narrowed to nothing.
 */
export function seamStartFrom(
  rollupRows: readonly SeamAnchorRow[] | undefined,
): string | undefined {
  if (!rollupRows?.length) return undefined;

  const newestByRegion = new Map<string, number>();

  for (const row of rollupRows) {
    if (!row.periodStart) continue;

    const start = Date.parse(row.periodStart);
    if (Number.isNaN(start)) continue;

    const end = row.periodEnd ? Date.parse(row.periodEnd) : Number.NaN;
    const ts = Number.isNaN(end) ? start : Math.max(start, end);

    const key = row.region ?? "";
    const current = newestByRegion.get(key);
    if (current === undefined || ts > current) newestByRegion.set(key, ts);
  }

  if (newestByRegion.size === 0) return undefined;

  const seam = Math.min(...newestByRegion.values());

  return new Date(seam).toISOString();
}

/** The end of the window `chartWindowBounds` describes, epoch-ms: the zoom's
 * end, else now. */
export function chartWindowEnd(
  zoom?: ZoomWindow,
  nowMs: number = Date.now(),
): number {
  return zoom?.to ?? nowMs;
}

/** Longest span, in days, of a raw pass that completes a rollup pass. The
 * server refuses an archived raw window over 31 days (archive.MaxWindow in
 * server/internal/archive/reader.go): this stays a day under it. It is not
 * RAW_RETENTION_MS on purpose, since a server can keep raw rows longer, and a
 * lagging aggregator leaves raw rows older than the retention. */
const RAW_SEAM_MAX_DAYS = 30;

/**
 * Where the raw pass of a window that also has a rollup tier starts: the seam
 * (see `seamStartFrom`), at most RAW_SEAM_MAX_DAYS before the window's end.
 *
 * The bound matters when the rollups leave a long hole up to the window's end:
 * none at all (a check created minutes ago) or none for months (a check that
 * was paused). Without it, a year view asks for a year of raw rows and the
 * server answers 400.
 */
export function rawSeamStart(
  rollupRows: readonly SeamAnchorRow[] | undefined,
  windowEndMs: number,
): string {
  const end = startOfMinute(new Date(windowEndMs));
  const earliest = subDays(end, RAW_SEAM_MAX_DAYS).toISOString();
  const seam = seamStartFrom(rollupRows);

  return seam && seam > earliest ? seam : earliest;
}

/** Builds the chart's **tier plan** for the current window (time range + check
 * period, or an explicit zoom window): at most two entries, the rollup tier
 * first and the raw tier second, never one query mixing the two. Exported so
 * the results-list route can issue the identical set of queries (same
 * react-query keys) to derive the observed region set and duration stats from
 * the chart's already-fetched window, with zero extra HTTP requests. When
 * `zoom` is passed, the window is `[zoom.from, zoom.to]` (server-side fetch,
 * not a client re-scale) and the tier is chosen from the zoom span.
 *
 * Raw is always requested alongside the rollups so the current open bucket
 * (which the aggregator never rolls up until it closes) is represented — but
 * as its OWN query, because `period_type IN ('raw','hour')` is implied by
 * neither partial index on `results` and forces a full sequential scan. The
 * aggregator deletes source rows after rollup, so raw + hour + day stay
 * disjoint in time; merging the tiers client-side yields exactly the rows the
 * single mixed query returned.
 *
 * `rawStartAfter` narrows the raw entry to the seam (see `rawSeamStart`). It
 * is ignored when there is no rollup tier — raw IS the tier for that window, so
 * narrowing it would delete the chart's data rather than its redundancy — and
 * it is clamped to the window start so a caller can never widen the fetch past
 * what was asked for.
 *
 * **If you change the tier lists this can emit, update the Go plan tests too.**
 * They enumerate these exact lists and EXPLAIN each one against a production-
 * sized fixture; nothing but this comment links the two languages, so a new
 * tier list added here is a query nobody has ever seen a plan for:
 *   - server/internal/db/postgres/chart_results_plan_postgres_test.go
 *   - server/internal/db/sqlite/chart_results_plan_test.go
 * The local guard that the lists never re-mix raw with a rollup tier lives in
 * web/dash0/src/components/checks/chart-fetch-params.test.ts. */
export function chartFetchParams(
  timeRange: TimeRange,
  periodMs: number | undefined,
  zoom?: ZoomWindow,
  rawStartAfter?: string,
): ChartTierFetch[] {
  return chartFetchParamsForWindow(
    chartWindowBounds(timeRange, zoom),
    chartRollupTier(timeRange, periodMs, zoom),
    rawStartAfter,
  );
}

/** `chartFetchParams` over a window the caller already fixed.
 *
 * An unzoomed window start is `startOfMinute(now)`, so `chartWindowBounds`
 * returns a DIFFERENT value either side of a minute boundary. The two passes
 * are evaluated at different moments — pass 2's plan is rebuilt when pass 1
 * settles, which can be seconds or minutes after mount — so re-deriving the
 * bound per pass would let a minute tick split the two tiers onto windows that
 * disagree, and split the raw query key between the chart and the check-detail
 * route (whose whole point is to be the SAME key, hence a cache hit rather than
 * a second HTTP request). Callers that run more than one pass resolve the
 * window once and hand it here. */
export function chartFetchParamsForWindow(
  window: Pick<ChartTierFetch, "periodStartAfter" | "periodEndBefore">,
  rollupTier: string,
  rawStartAfter?: string,
): ChartTierFetch[] {
  const tiers: ChartTierFetch[] = [];

  if (rollupTier) {
    tiers.push({
      ...window,
      periodType: rollupTier,
      with: CHART_WITH_FIELDS,
      size: 1000,
    });
  }

  const rawStart =
    rollupTier && rawStartAfter && rawStartAfter > window.periodStartAfter
      ? rawStartAfter
      : window.periodStartAfter;

  tiers.push({
    ...window,
    periodStartAfter: rawStart,
    periodType: "raw",
    with: CHART_WITH_FIELDS,
    size: 1000,
  });

  return tiers;
}

/** Most results the server reads from the archive for one raw list
 * (archive.MaxResults on the server, spec 2026-11-28-02). */
export const ARCHIVE_MAX_RESULTS = 10_000;

/** Up to this many results a past window's archived detail is loaded and drawn
 * without a click (two days of a 1-minute check). Above it the chart waits for
 * the "Show the N individual results" button. */
export const ARCHIVE_CHART_AUTO_MAX = 3_000;

/** True when the archived individual rows of a past window are shown (table and
 * chart): the detail is readable and either small enough to load unasked or
 * the user clicked for it. Not archived or over the limit: rollups stay. */
export function showArchivedDetail(
  hint: ArchiveHint | null,
  clicked: boolean,
): boolean {
  if (hint?.kind !== "available") return false;

  return clicked || hint.total <= ARCHIVE_CHART_AUTO_MAX;
}

/** What the rollup rows of a past window say about reading its raw rows back. */
export type ArchiveHint =
  | { kind: "none" }
  | { kind: "tooMany"; total: number }
  | { kind: "available"; total: number; probe: boolean };

/** True for a zoom window that starts older than the raw retention: its raw
 * rows only exist in the archive. */
export function isPastRawWindow(
  zoom: ZoomWindow | undefined,
  nowMs: number = Date.now(),
): boolean {
  return zoom != null && zoom.from < nowMs - RAW_RETENTION_MS;
}

/** Summarises the rollup rows of a past window (their `archived` flag and the
 * sum of `totalChecks`): no detail when every row says it was not archived,
 * too many to list when the sum is over the limit, else readable. `probe` is
 * true when no row is known to be archived (a `null` flag): the list may come
 * back empty. Null for an empty window (nothing to say). */
export function archiveHintFor(
  rows: ReadonlyArray<{ archived?: boolean; totalChecks?: number }>,
): ArchiveHint | null {
  if (rows.length === 0) return null;
  if (rows.every((row) => row.archived === false)) return { kind: "none" };

  const total = rows.reduce((sum, row) => sum + (row.totalChecks ?? 0), 0);
  if (total > ARCHIVE_MAX_RESULTS) return { kind: "tooMany", total };

  return {
    kind: "available",
    total,
    probe: !rows.some((row) => row.archived === true),
  };
}

/** Coverage key of the archived rows of every region, for a regionless bucket. */
const ANY_REGION = "\u0000any";

/** Row shape `withArchivedDetail` needs — structural, like `SeamAnchorRow`. */
export interface ArchivedMergeRow {
  uid?: string;
  periodType?: string;
  periodStart?: string;
  periodEnd?: string;
  region?: string;
}

/**
 * The rows the chart draws for a past window once its archived individual
 * results are loaded: those results, plus every rollup bucket the archive has
 * nothing under.
 *
 * The archive only holds what a compaction deleted while archiving was on, so
 * a window reaching back before archiving started (or with archiving off for a
 * while) is covered only in part. Drawing the archived rows alone left the
 * rest of the window empty. A rollup bucket is replaced only when an archived
 * row of the same region (any region, for a bucket without one) starts inside
 * it. The raw rows of the window are
 * dropped: the archive list already merges the raw rows the database still
 * has.
 */
export function withArchivedDetail<T extends ArchivedMergeRow>(
  windowRows: readonly T[],
  archivedRows: readonly T[],
): T[] {
  const startsByRegion = new Map<string, number[]>();

  for (const row of archivedRows) {
    const start = row.periodStart ? Date.parse(row.periodStart) : Number.NaN;
    if (Number.isNaN(start)) continue;

    // A rollup bucket with no region is matched against every region.
    for (const key of [row.region ?? "", ANY_REGION]) {
      const starts = startsByRegion.get(key) ?? [];
      starts.push(start);
      startsByRegion.set(key, starts);
    }
  }

  for (const starts of startsByRegion.values()) starts.sort((a, b) => a - b);

  const covered = (row: T, from: number, to: number): boolean => {
    const starts = startsByRegion.get(row.region ?? ANY_REGION);
    if (!starts) return false;

    // First archived start >= from, then check it is before the bucket's end.
    let lo = 0;
    let hi = starts.length;
    while (lo < hi) {
      const mid = (lo + hi) >> 1;
      if (starts[mid] < from) lo = mid + 1;
      else hi = mid;
    }

    return lo < starts.length && starts[lo] < to;
  };

  const uncoveredRollups = windowRows.filter((row) => {
    if (row.periodType === "raw" || !row.periodStart || !row.periodEnd) {
      return false;
    }

    const from = Date.parse(row.periodStart);
    const to = Date.parse(row.periodEnd);
    if (Number.isNaN(from) || Number.isNaN(to)) return false;

    return !covered(row, from, to);
  });

  return mergeResultTiers<T>([uncoveredRollups, [...archivedRows]]);
}
