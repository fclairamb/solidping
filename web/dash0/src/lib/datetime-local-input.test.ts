import { afterEach, describe, expect, it } from "vitest";

import { toDatetimeLocalValue } from "@/lib/datetime-local-input";

const originalTZ = process.env.TZ;

afterEach(() => {
  process.env.TZ = originalTZ;
});

describe("toDatetimeLocalValue", () => {
  it("formats the local wall-clock, not UTC", () => {
    process.env.TZ = "Europe/Paris";
    expect(toDatetimeLocalValue("2026-12-04T22:40:00Z")).toBe("2026-12-04T23:40");
  });

  it("round-trips through new Date() unchanged outside UTC", () => {
    for (const tz of ["Europe/Paris", "America/New_York", "Asia/Kolkata"]) {
      process.env.TZ = tz;
      const iso = "2026-07-01T09:05:00.000Z";
      expect(new Date(toDatetimeLocalValue(iso)).toISOString()).toBe(iso);
    }
  });
});
