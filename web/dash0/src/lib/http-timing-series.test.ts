import { describe, expect, it } from "vitest";

import { buildTimingSeries } from "./http-timing-series";

describe("buildTimingSeries", () => {
  it("averages per phase over the rows that carry it, sorted by time", () => {
    const series = buildTimingSeries([
      { periodStart: "2026-10-12T10:01:00Z", metrics: { tls_time_ms: 10 } },
      {
        periodStart: "2026-10-12T10:00:00Z",
        metrics: { tls_time_ms: 20, connect_time_ms: 4 },
      },
      { periodStart: "2026-10-12T10:00:00Z", metrics: { connect_time_ms: 8 } },
      { periodStart: "2026-10-12T10:02:00Z", metrics: null },
    ]);
    expect(series).toHaveLength(3);
    expect(series[2].tls).toBeNull();
    expect(series[0].ts).toBeLessThan(series[1].ts);
    expect(series[0].tls).toBe(20);
    expect(series[0].connect).toBe(6);
    expect(series[1].connect).toBeUndefined();
  });

  it("keeps one slot per row, with null phases for a row without metrics", () => {
    const series = buildTimingSeries([
      { periodStart: "2026-10-12T12:00:00Z", metrics: { dns_time_ms: 5 } },
      { periodStart: "2026-10-12T10:00:00Z", metrics: { dns_time_ms: 3 } },
      { periodStart: "2026-10-12T11:00:00Z", metrics: null },
      { periodStart: "2026-10-12T13:00:00Z", metrics: { other: 1 } },
    ]);
    expect(series.map((p) => p.dns)).toEqual([3, null, 5, null]);
    expect(series.map((p) => p.ts)).toEqual(
      [...series.map((p) => p.ts)].sort((a, b) => a - b),
    );
    expect(series[1].connect).toBeNull();
  });

  it("is empty when no row carries timing metrics", () => {
    expect(
      buildTimingSeries([
        { periodStart: "2026-10-12T10:00:00Z", metrics: null },
        { periodStart: "2026-10-12T11:00:00Z", metrics: {} },
      ]),
    ).toEqual([]);
  });

  it("draws a failed result with partial phases as a gap", () => {
    const series = buildTimingSeries([
      { periodStart: "2026-10-12T10:00:00Z", status: "up", metrics: { dns_time_ms: 3, ttfb_time_ms: 5, download_time_ms: 1 } },
      { periodStart: "2026-10-12T10:01:00Z", status: "down", metrics: { dns_time_ms: 3 } },
      { periodStart: "2026-10-12T10:02:00Z", status: "down", metrics: { dns_time_ms: 3, ttfb_time_ms: 5, download_time_ms: 2 } },
    ]);
    expect(series.map((p) => p.dns)).toEqual([3, null, 3]);
  });

  it("handles rollups: all failed or mixed incomplete is a gap, mixed complete is kept", () => {
    const series = buildTimingSeries([
      { periodStart: "2026-10-12T10:00:00Z", totalChecks: 4, successfulChecks: 0, metrics: { dns_time_ms: 3 } },
      { periodStart: "2026-10-12T10:01:00Z", totalChecks: 4, successfulChecks: 2, metrics: { dns_time_ms: 4 } },
      { periodStart: "2026-10-12T10:02:00Z", totalChecks: 4, successfulChecks: 2, metrics: { dns_time_ms: 6, ttfb_time_ms: 5, download_time_ms: 1 } },
      { periodStart: "2026-10-12T10:03:00Z", totalChecks: 4, successfulChecks: 4, metrics: { dns_time_ms: 7 } },
    ]);
    expect(series.map((p) => p.dns)).toEqual([null, null, 6, 7]);
  });

  it("turns raw-style rows (no periodType, null metrics) into null slots", () => {
    const series = buildTimingSeries([
      { periodStart: "2026-10-12T10:00:00Z", status: "up", metrics: { ttfb_time_ms: 5, download_time_ms: 1 } },
      { periodStart: "2026-10-12T10:01:00Z", status: "down", metrics: null },
      { periodStart: "2026-10-12T10:02:00Z", status: "up", metrics: null },
    ]);
    expect(series).toHaveLength(3);
    expect(series[1].ttfb).toBeNull();
    expect(series[2].dns).toBeNull();
  });
});
