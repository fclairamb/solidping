import { describe, expect, it } from "vitest";
import type { TFunction } from "i18next";
import type { RegionCapacity } from "@/api/hooks";
import {
  adviceText,
  capacityRegionLabel,
  formatSecondOfHour,
  peakUtilization,
  usableRunners,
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

  it("computes the use of the usable runners", () => {
    expect(usableRunners(base)).toBe(40);
    expect(peakUtilization(base)).toBe(0.5);
    expect(peakUtilization({ ...base, capacity: 5, fastLaneReserved: 5 })).toBeNull();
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
