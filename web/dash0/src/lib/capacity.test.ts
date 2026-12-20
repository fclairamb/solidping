import { describe, expect, it } from "vitest";
import type { TFunction } from "i18next";
import type { RegionCapacity, RegionDefinition } from "@/api/hooks";
import {
  adviceText,
  capacityRegionId,
  capacityRegionLabel,
  formatSecondOfHour,
  axisTicks,
  peakUtilization,
  slowPeakUtilization,
  slowRunners,
  capacityStatus,
  statusVariant,
} from "./capacity";

// A fake t that shows the key and its options, so the tests read what was asked.
const t = ((key: string, opts?: Record<string, unknown>) =>
  opts ? `${key} ${JSON.stringify(opts)}` : key) as unknown as TFunction;

const base: RegionCapacity = {
  region: "eu",
  workers: 2,
  capacity: 50,
  fastLaneReserved: 10,
  avgBusy: 5,
  peakBusy: 20,
  delayP95Ms: 100,
  verdict: "ok",
  recommendedCapacity: 39,
  advice: "Peak load is 20.0 runners out of 50.",
};

describe("capacity helpers", () => {
  it("labels the region-less jobs and falls back to the slug", () => {
    expect(capacityRegionLabel(t, [], "")).toBe("server:capacity.anyRegion");
    expect(capacityRegionLabel(t, [], "eu")).toBe("eu");
    const regions = [{ slug: "@site", name: "Site", emoji: "🏢" }] as RegionDefinition[];
    expect(capacityRegionLabel(t, regions, "@site", "acme", "acme")).toBe("🏢 Site · acme");
    expect(capacityRegionLabel(t, regions, "@site", "other", "acme")).toBe("@site · other");
  });

  it("gives every sizing row its own id", () => {
    expect(capacityRegionId({ region: "" })).toBe("any");
    expect(capacityRegionId({ region: "eu" })).toBe("eu");
    expect(capacityRegionId({ region: "@site", organization: "acme" })).toBe("@site-acme");
  });

  it("shows a removable worker and a pool far above the need as over-sized", () => {
    expect(capacityStatus({ verdict: "remove", adviceCode: "remove_worker" })).toBe("oversized");
    expect(capacityStatus({ verdict: "ok", adviceCode: "lower_pool" })).toBe("oversized");
    expect(capacityStatus({ verdict: "ok", adviceCode: "ok" })).toBe("ok");
    expect(capacityStatus({ verdict: "add" })).toBe("add");
    expect(capacityStatus({ verdict: "unknown" })).toBe("unknown");
  });

  it("maps every status to a badge variant", () => {
    expect(statusVariant("add")).toBe("warning");
    expect(statusVariant("oversized")).toBe("default");
    expect(statusVariant("ok")).toBe("success");
    expect(statusVariant("unknown")).toBe("secondary");
  });

  it("judges the whole load against every runner, the reserve included", () => {
    expect(peakUtilization(base)).toBe(0.4);
    expect(peakUtilization({ ...base, capacity: 0 })).toBeNull();
    // 25 runners, 20 reserved for fast checks, a peak of 7.4: 30 %, not 148 %.
    expect(peakUtilization({ ...base, capacity: 25, fastLaneReserved: 20, peakBusy: 7.4 })).toBeCloseTo(0.296);
  });

  it("judges the slow-lane load against the runners left to slow checks", () => {
    expect(slowRunners(base)).toBe(40);
    expect(slowPeakUtilization({ ...base, slowPeakBusy: 10 })).toBe(0.25);
    expect(slowPeakUtilization(base)).toBeNull();
    expect(slowPeakUtilization({ ...base, fastLaneReserved: 0, slowPeakBusy: 10 })).toBeNull();
    expect(slowPeakUtilization({ ...base, capacity: 10, slowPeakBusy: 1 })).toBeNull();
  });

  it("picks round axis ticks", () => {
    expect(axisTicks(25)).toEqual([0, 10, 20, 30]);
    expect(axisTicks(7.4)).toEqual([0, 2, 4, 6, 8]);
    expect(axisTicks(100)).toEqual([0, 50, 100]);
    expect(axisTicks(0)).toEqual([0, 1]);
  });

  it("formats a second of the hour", () => {
    expect(formatSecondOfHour(0)).toBe("00:00");
    expect(formatSecondOfHour(754)).toBe("12:34");
    expect(formatSecondOfHour(3599)).toBe("59:59");
  });

  it("words the advice from its code, and keeps the server text without one", () => {
    expect(adviceText(t, base)).toBe(base.advice);
    expect(adviceText(t, { ...base, adviceCode: "ok" })).toBe("server:capacity.advice.ok");
    expect(adviceText(t, { ...base, adviceCode: "lower_pool", poolPerWorker: 6 })).toBe(
      'server:capacity.advice.lowerPool {"pool":6}',
    );
    expect(adviceText(t, { ...base, adviceCode: "no_worker" })).toBe(
      "server:capacity.advice.noWorker",
    );
    expect(adviceText(t, { ...base, adviceCode: "pool_unreported" })).toBe(
      "server:capacity.advice.poolUnreported",
    );
    expect(adviceText(t, { ...base, adviceCode: "raise_pool", poolPerWorker: 30 })).toBe(
      'server:capacity.advice.raisePool {"count":2,"pool":30}',
    );
    expect(adviceText(t, { ...base, adviceCode: "add_worker" })).toBe(
      'server:capacity.advice.addWorker {"runners":39}',
    );
    expect(
      adviceText(t, {
        ...base,
        adviceCode: "remove_worker",
        capacityWithoutLargest: 25,
        neededWithoutLargest: 12,
      }),
    ).toBe('server:capacity.advice.removeWorker {"remaining":25,"needed":12}');
  });
});
