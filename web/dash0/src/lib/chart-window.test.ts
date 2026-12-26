import { describe, expect, it } from "vitest";

import {
  chartFetchParams,
  archiveHintFor,
  ARCHIVE_CHART_AUTO_MAX,
  showArchivedDetail,
  type ArchiveHint,
  chartRollupTier,
  isPastRawWindow,
  getStartFor,
  rawSeamStart,
  seamStartFrom,
  withArchivedDetail,
} from "@/lib/chart-window";

const ONE_HOUR = 3_600_000;
const ONE_MINUTE = 60_000;

function iso(msAgo: number): string {
  return new Date(Date.now() - msAgo).toISOString();
}

describe("seamStartFrom", () => {
  it("returns undefined when pass 1 produced nothing usable", () => {
    // A check younger than one rollup bucket has raw and NOTHING else — if the
    // seam were "now" here the chart would render empty for its whole first
    // hour of life.
    expect(seamStartFrom(undefined)).toBeUndefined();
    expect(seamStartFrom([])).toBeUndefined();
    expect(seamStartFrom([{ region: "eu" }])).toBeUndefined();
    expect(seamStartFrom([{ periodStart: "not-a-date" }])).toBeUndefined();
  });

  it("anchors on the newest rollup bucket the pass returned", () => {
    const newest = iso(ONE_HOUR);
    expect(
      seamStartFrom([
        { periodStart: iso(5 * ONE_HOUR), region: "eu" },
        { periodStart: newest, region: "eu" },
        { periodStart: iso(3 * ONE_HOUR), region: "eu" },
      ]),
    ).toBe(new Date(newest).toISOString());
  });

  it("widens the seam to the OLDEST per-region newest bucket", () => {
    // us is six hours behind eu. A global maximum would set the seam from eu
    // and leave us with neither a rollup nor raw over the difference — a
    // six-hour hole in one region's line that nothing else would fill.
    const lagging = iso(6 * ONE_HOUR);
    const seam = seamStartFrom([
      { periodStart: iso(ONE_HOUR), region: "eu" },
      { periodStart: iso(2 * ONE_HOUR), region: "eu" },
      { periodStart: lagging, region: "us" },
      { periodStart: iso(9 * ONE_HOUR), region: "us" },
    ]);

    expect(seam).toBe(new Date(lagging).toISOString());
  });

  it("treats rows with no region as one group", () => {
    const newest = iso(ONE_HOUR);
    expect(
      seamStartFrom([{ periodStart: iso(4 * ONE_HOUR) }, { periodStart: newest }]),
    ).toBe(new Date(newest).toISOString());
  });
});

describe("rawSeamStart", () => {
  const now = Date.parse("2026-12-02T16:37:38Z");
  const DAY = 24 * ONE_HOUR;
  /** archive.MaxWindow on the server: a longer archived raw window is a 400. */
  const SERVER_MAX = 31 * DAY;

  it("keeps the seam of a recent rollup", () => {
    const periodStart = new Date(now - 2 * ONE_HOUR).toISOString();
    expect(rawSeamStart([{ periodStart }], now)).toBe(periodStart);
  });

  it("bounds the raw window when there is no rollup, or only an old one", () => {
    const old = [{ periodStart: new Date(now - 90 * DAY).toISOString() }];
    for (const rows of [undefined, [], old]) {
      const span = now - Date.parse(rawSeamStart(rows, now));
      expect(span).toBeGreaterThanOrEqual(29 * DAY);
      expect(span).toBeLessThan(SERVER_MAX);
    }
  });

  it("measures the bound from the end of a past window", () => {
    const end = now - 365 * DAY;
    const span = end - Date.parse(rawSeamStart([], end));
    expect(span).toBeGreaterThanOrEqual(29 * DAY);
    expect(span).toBeLessThan(SERVER_MAX);
  });
});

describe("chartFetchParams raw seam", () => {
  it("narrows raw to the seam on a month view while the rollup keeps the window", () => {
    const seam = iso(ONE_HOUR);
    const plan = chartFetchParams("month", ONE_MINUTE, undefined, seam);
    const [rollup, raw] = plan;

    expect(plan).toHaveLength(2);
    expect(rollup.periodType).toBe("hour,day");
    expect(raw.periodType).toBe("raw");

    const windowStart = rollup.periodStartAfter;
    expect(raw.periodStartAfter).toBe(seam);
    expect(new Date(raw.periodStartAfter).getTime()).toBeGreaterThan(
      new Date(windowStart).getTime(),
    );

    // The point of the whole spec, stated as arithmetic: a 1-minute check in
    // 3 regions over the seam fits in ONE page of 1000, where the same check
    // over the raw-retention window (24 h) would need five.
    const pointsInSeam =
      ((Date.now() - new Date(raw.periodStartAfter).getTime()) / ONE_MINUTE) * 3;
    expect(pointsInSeam).toBeLessThanOrEqual(raw.size);
    expect((24 * 60 * 3) / raw.size).toBeGreaterThan(4);
  });

  it("ignores the seam when raw IS the tier for the range", () => {
    // Positive control for the narrowing: on an hour view (and on a day view of
    // a check slower than 5 min) there is no rollup pass, so narrowing raw
    // would delete the chart's data rather than its redundancy.
    for (const [range, periodMs] of [
      ["hour", ONE_MINUTE],
      ["day", 15 * ONE_MINUTE],
    ] as const) {
      expect(chartRollupTier(range, periodMs)).toBe("");

      const plan = chartFetchParams(range, periodMs, undefined, iso(ONE_HOUR));
      expect(plan).toHaveLength(1);
      expect(plan[0].periodType).toBe("raw");
      expect(plan[0].periodStartAfter).toBe(getStartFor(range));
    }
  });

  it("never lets a seam widen the fetch past the requested window", () => {
    // A seam older than the window start (a stale rollup page from a wider
    // range still in cache) must not turn into a wider raw query.
    const plan = chartFetchParams("week", ONE_MINUTE, undefined, iso(90 * 24 * ONE_HOUR));
    const [rollup, raw] = plan;
    expect(raw.periodStartAfter).toBe(rollup.periodStartAfter);
  });

  it("keeps the zoom's upper bound on the narrowed raw entry", () => {
    const to = Date.now();
    const from = to - 30 * 24 * ONE_HOUR;
    const seam = new Date(to - ONE_HOUR).toISOString();
    const plan = chartFetchParams("month", ONE_MINUTE, { from, to }, seam);

    for (const entry of plan) {
      expect(entry.periodEndBefore).toBe(new Date(to).toISOString());
    }
    expect(plan[1].periodStartAfter).toBe(seam);
    expect(plan[0].periodStartAfter).toBe(new Date(from).toISOString());
  });

  it("still asks for raw over the full window when there is no seam", () => {
    // Pass 1 empty must not short-circuit pass 2 (brand-new check).
    const plan = chartFetchParams("month", ONE_MINUTE, undefined, undefined);
    expect(plan[1].periodStartAfter).toBe(plan[0].periodStartAfter);
  });
});

describe("chartRollupTier raw retention fallback", () => {
  it("uses the hourly rollup for a sparse day window older than raw retention", () => {
    const now = Date.parse("2026-10-02T12:00:00Z");
    const DAY = 24 * 3_600_000;
    const previous = { from: now - 2 * DAY, to: now - DAY };

    // Sparse check: raw is the tier for the current day view...
    expect(chartRollupTier("day", 15 * 60_000, undefined, now)).toBe("");
    // ...but the previous 24h has no raw rows left, so it must read rollups.
    expect(chartRollupTier("day", 15 * 60_000, previous, now)).toBe("hour,day,month");
    // A recent zoom stays on raw.
    expect(
      chartRollupTier("day", 15 * 60_000, { from: now - 3_600_000, to: now }, now),
    ).toBe("");
  });
});

describe("chartRollupTier archived past window", () => {
  const now = Date.parse("2026-10-02T12:00:00Z");
  const DAY = 24 * 3_600_000;
  const previous = { from: now - 2 * DAY, to: now - DAY };

  it("reads raw from the archive for a sparse past window whose rollups are archived", () => {
    expect(chartRollupTier("day", 15 * 60_000, previous, now, true)).toBe("");
    // Not archived: still the rollup fallback.
    expect(chartRollupTier("day", 15 * 60_000, previous, now, false)).toBe("hour,day,month");
  });

  it("keeps the hourly rollup of a dense check over a day, archived or not", () => {
    expect(chartRollupTier("day", 30_000, previous, now, true)).toBe("hour,day,month");
  });

  it("draws raw for a past hour window of a dense check when archived", () => {
    const pastHour = { from: now - 3 * DAY, to: now - 3 * DAY + 3_600_000 };
    expect(chartRollupTier("day", 30_000, pastHour, now, false)).toBe("hour,day,month");
    expect(chartRollupTier("hour", 30_000, pastHour, now, true)).toBe("");
  });
});

describe("archiveHintFor", () => {
  it("is null for an empty window", () => {
    expect(archiveHintFor([])).toBeNull();
  });

  it("offers the archived rows under the limit", () => {
    expect(
      archiveHintFor([
        { archived: true, totalChecks: 60 },
        { archived: true, totalChecks: 60 },
      ]),
    ).toEqual({ kind: "available", total: 120, probe: false });
  });

  it("says too many over 10,000 results", () => {
    expect(archiveHintFor([{ archived: true, totalChecks: 10_001 }])).toEqual({
      kind: "tooMany",
      total: 10_001,
    });
  });

  it("says none when every row was compacted with archiving off", () => {
    expect(archiveHintFor([{ archived: false, totalChecks: 60 }])).toEqual({
      kind: "none",
    });
  });

  it("probes when the flag is unknown", () => {
    expect(archiveHintFor([{ totalChecks: 60 }])).toEqual({
      kind: "available",
      total: 60,
      probe: true,
    });
  });
});

describe("isPastRawWindow", () => {
  const now = Date.parse("2026-10-02T12:00:00Z");

  it("is true for a window that starts before the raw retention", () => {
    expect(isPastRawWindow({ from: now - 48 * 3_600_000, to: now }, now)).toBe(true);
    expect(isPastRawWindow({ from: now - 3_600_000, to: now }, now)).toBe(false);
    expect(isPastRawWindow(undefined, now)).toBe(false);
  });
});

describe("showArchivedDetail", () => {
  const available = (total: number): ArchiveHint => ({
    kind: "available",
    total,
    probe: false,
  });

  it("draws individual rows under the auto limit", () => {
    expect(showArchivedDetail(available(120), false)).toBe(true);
    expect(showArchivedDetail(available(ARCHIVE_CHART_AUTO_MAX), false)).toBe(true);
  });

  it("keeps rollups over the auto limit until clicked", () => {
    expect(showArchivedDetail(available(ARCHIVE_CHART_AUTO_MAX + 1), false)).toBe(false);
    expect(showArchivedDetail(available(ARCHIVE_CHART_AUTO_MAX + 1), true)).toBe(true);
  });

  it("keeps rollups when not archived or over 10,000", () => {
    expect(showArchivedDetail({ kind: "none" }, true)).toBe(false);
    expect(showArchivedDetail({ kind: "tooMany", total: 10_001 }, true)).toBe(false);
    expect(showArchivedDetail(null, true)).toBe(false);
  });
});

describe("chartRollupTier past windows read the daily and monthly rollups too", () => {
  const now = Date.parse("2026-12-02T16:37:38Z");
  const DAY = 24 * 3_600_000;

  it("asks for every rollup tier on a week-long zoom older than the hourly retention", () => {
    // A month view zoomed on 6 days, 8 to 14 days ago: its hourly rollups were
    // compacted into daily ones, so "hour" alone came back empty.
    const zoom = { from: now - 13.6 * DAY, to: now - 7.7 * DAY };
    expect(chartRollupTier("month", 60_000, zoom, now)).toBe("hour,day,month");
    expect(chartRollupTier("week", 60_000, zoom, now)).toBe("hour,day,month");
  });

  it("reads the monthly rollups of a zoom months back in a year view", () => {
    // 4 to 5 months ago: the daily rollups were compacted into monthly ones
    // after aggregation.retention_day (2 months), so "hour,day" came back empty.
    const zoom = { from: now - 150 * DAY, to: now - 120 * DAY };
    expect(chartRollupTier("year", 60_000, zoom, now)).toBe("hour,day,month");
  });

  it("reads every rollup tier on a year view", () => {
    expect(chartRollupTier("year", 60_000, undefined, now)).toBe("hour,day,month");
    expect(chartRollupTier("year", 15 * 60_000, undefined, now)).toBe("hour,day,month");
  });

  it("keeps hour alone for a window within the raw retention", () => {
    expect(chartRollupTier("week", 60_000, undefined, now)).toBe("hour");
    expect(
      chartRollupTier("week", 60_000, { from: now - 3 * DAY, to: now }, now),
    ).toBe("hour,day,month");
    expect(
      chartRollupTier("week", 60_000, { from: now - 20 * 3_600_000, to: now }, now),
    ).toBe("hour");
  });
});

describe("withArchivedDetail", () => {
  const H = 3_600_000;
  const t0 = Date.parse("2026-11-27T02:00:00Z");
  const at = (ms: number) => new Date(ms).toISOString();
  const bucket = (h: number, region: string, archived?: boolean) => ({
    uid: `hour-${region}-${h}`,
    periodType: "hour",
    periodStart: at(t0 + h * H),
    periodEnd: at(t0 + (h + 1) * H),
    region,
    archived,
  });
  const raw = (ms: number, region: string) => ({
    uid: `raw-${region}-${ms}`,
    periodType: "raw",
    periodStart: at(ms),
    region,
  });

  it("keeps the rollup buckets the archive does not cover", () => {
    // Archiving started at hour 2: hours 0-1 only exist as rollups.
    const window = [0, 1, 2, 3].map((h) => bucket(h, "eu", h >= 2 ? true : undefined));
    const archived = [2, 3].flatMap((h) => [
      raw(t0 + h * H, "eu"),
      raw(t0 + h * H + 30 * 60_000, "eu"),
    ]);

    const rows = withArchivedDetail(window, archived);

    expect(rows.map((r) => r.uid)).toEqual([
      `raw-eu-${t0 + 3 * H + 30 * 60_000}`,
      `raw-eu-${t0 + 3 * H}`,
      `raw-eu-${t0 + 2 * H + 30 * 60_000}`,
      `raw-eu-${t0 + 2 * H}`,
      "hour-eu-1",
      "hour-eu-0",
    ]);
  });

  it("matches coverage per region", () => {
    const window = [bucket(0, "eu"), bucket(0, "us")];
    const archived = [raw(t0 + 10 * 60_000, "eu")];

    const rows = withArchivedDetail(window, archived);

    expect(rows.map((r) => r.uid).sort()).toEqual(
      [`raw-eu-${t0 + 10 * 60_000}`, "hour-us-0"].sort(),
    );
  });

  it("covers a regionless bucket with the archived rows of any region", () => {
    const regionless = { ...bucket(0, "eu"), region: undefined };
    const rows = withArchivedDetail([regionless], [raw(t0 + 60_000, "eu")]);

    expect(rows.map((r) => r.uid)).toEqual([`raw-eu-${t0 + 60_000}`]);
  });

  it("drops the window's raw rows, which the archive list already carries", () => {
    const seam = raw(t0 + 5 * H, "eu");
    const rows = withArchivedDetail([seam, bucket(0, "eu")], [seam]);

    expect(rows.map((r) => r.uid)).toEqual([seam.uid, "hour-eu-0"]);
  });
});
