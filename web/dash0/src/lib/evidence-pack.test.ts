import { describe, expect, it } from "vitest";
import { customRange, isValidRange, PACK_FILES, presetRange } from "./evidence-pack";

describe("presetRange", () => {
  it("last month, across a year boundary", () => {
    expect(presetRange("lastMonth", new Date(2027, 0, 15))).toEqual({
      from: "2026-12-01",
      to: "2027-01-01",
    });
    expect(presetRange("lastMonth", new Date(2026, 11, 13))).toEqual({
      from: "2026-11-01",
      to: "2026-12-01",
    });
  });

  it("last quarter is the previous calendar quarter", () => {
    expect(presetRange("lastQuarter", new Date(2026, 11, 13))).toEqual({
      from: "2026-07-01",
      to: "2026-10-01",
    });
    expect(presetRange("lastQuarter", new Date(2027, 1, 2))).toEqual({
      from: "2026-10-01",
      to: "2027-01-01",
    });
    expect(presetRange("custom", new Date(2026, 3, 1))).toEqual({
      from: "2026-01-01",
      to: "2026-04-01",
    });
  });

  it("last year is the previous calendar year", () => {
    expect(presetRange("lastYear", new Date(2026, 11, 13))).toEqual({
      from: "2025-01-01",
      to: "2026-01-01",
    });
  });
});

describe("customRange and isValidRange", () => {
  it("excludes the day after the included last day", () => {
    expect(customRange("2026-01-01", "2026-01-31")).toEqual({ from: "2026-01-01", to: "2026-02-01" });
    expect(customRange("2026-12-01", "2026-12-31")).toEqual({ from: "2026-12-01", to: "2027-01-01" });
    expect(customRange("", "2026-01-31")).toEqual({ from: "", to: "" });
    expect(customRange("2026-01-01", "")).toEqual({ from: "2026-01-01", to: "" });
  });

  it("accepts up to 366 days and refuses the rest", () => {
    expect(isValidRange({ from: "2026-01-01", to: "2026-02-01" })).toBe(true);
    expect(isValidRange({ from: "2025-01-01", to: "2026-01-01" })).toBe(true);
    expect(isValidRange({ from: "2024-01-01", to: "2025-01-02" })).toBe(false);
    expect(isValidRange({ from: "2026-02-01", to: "2026-01-01" })).toBe(false);
    expect(isValidRange({ from: "2026-02-01", to: "2026-02-01" })).toBe(false);
    expect(isValidRange({ from: "", to: "2026-02-01" })).toBe(false);
  });

  it("lists the eleven files of the pack", () => {
    const names = PACK_FILES.map((file) => file.name);
    expect(names).toHaveLength(11);
    expect(names).toContain("coverage.csv");
    expect(names[names.length - 1]).toBe("manifest.json");
  });
});
