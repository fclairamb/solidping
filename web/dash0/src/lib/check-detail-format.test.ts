import { describe, expect, it } from "vitest";
import {
  formatDuration,
  formatResultTime,
  parsePeriodMs,
} from "./check-detail-format";

describe("formatDuration", () => {
  it.each([
    [0, "0s"],
    [12_500, "12s"],
    [65_000, "1m 5s"],
    [3_720_000, "1h 2m"],
    [183_600_000, "2d 3h"],
  ])("formats %d ms as %s", (ms, want) => {
    expect(formatDuration(ms)).toBe(want);
  });
});

describe("parsePeriodMs", () => {
  it.each([
    [undefined, undefined],
    ["", undefined],
    ["00:00:10", 10_000],
    ["01:02:03", 3_723_000],
    ["00:00:00", undefined],
    ["10", undefined],
    ["aa:00:10", undefined],
  ])("parses %s", (period, want) => {
    expect(parsePeriodMs(period)).toBe(want);
  });
});

describe("formatResultTime", () => {
  const now = new Date(2026, 11, 12, 15, 0, 0);

  it("shows only the time for today", () => {
    const iso = new Date(2026, 11, 12, 9, 30, 0).toISOString();
    expect(formatResultTime(iso, now)).toBe(new Date(iso).toLocaleTimeString());
  });

  it("shows the date and time for another day", () => {
    const iso = new Date(2026, 11, 11, 9, 30, 0).toISOString();
    expect(formatResultTime(iso, now)).toBe(new Date(iso).toLocaleString());
  });
});
