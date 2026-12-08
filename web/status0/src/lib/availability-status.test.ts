import { describe, test, expect } from "bun:test";
import {
  AVAILABILITY_THRESHOLD_DEGRADED,
  AVAILABILITY_THRESHOLD_UP,
  availabilityFill,
  classifyAvailabilityCounts,
  formatAvailabilityPct,
  isPartiallyMeasured,
} from "./availability-status";

// The Go authority is uptimebar.Classify (server/internal/uptimebar/classify.go).
// These tests pin the TypeScript twin used for the ONE case the server cannot
// answer: a multi-region response-time slot merged on the client.

describe("classifyAvailabilityCounts", () => {
  test("mirrors the server's default thresholds", () => {
    expect(AVAILABILITY_THRESHOLD_UP).toBe(99.9);
    expect(AVAILABILITY_THRESHOLD_DEGRADED).toBe(99.0);
  });

  test("treats an empty slot as no-data, never as 100%", () => {
    expect(classifyAvailabilityCounts(0, 0)).toBe("noData");
    // The positive control: a genuinely perfect slot IS up, so "noData" above
    // is about absence and not a blanket fallback.
    expect(classifyAvailabilityCounts(60, 60)).toBe("up");
  });

  test("never paints a single failed sample red", () => {
    // 59/60 = 98.3%, well under the degraded threshold, but one failure only.
    expect(classifyAvailabilityCounts(59, 60)).toBe("degraded");
    // Two failures may go red — proving the guard is a guard and not a blanket
    // refusal to ever classify down.
    expect(classifyAvailabilityCounts(58, 60)).toBe("down");
  });

  test("honours the page's own thresholds", () => {
    // 55/60 = 91.7%: red on the defaults, green on a lenient page.
    expect(classifyAvailabilityCounts(55, 60)).toBe("down");
    expect(classifyAvailabilityCounts(55, 60, 90, 80)).toBe("up");
  });

  test("sums rather than averages: the bigger region weighs more", () => {
    // Region A: 60 probes, all up. Region B: 1 probe, down.
    // Summed  → 60/61 = 98.4% (degraded, one failure).
    // Averaged → (100 + 0) / 2 = 50% (down). Only one of these can be right,
    // and the server's rule is the sum.
    expect(classifyAvailabilityCounts(60, 61)).toBe("degraded");
  });
});

// The TypeScript twin of uptimebar.ClassifyStatsExcludingMaintenance (spec
// 2026-12-08-06). The first case is the positive control: with no maintenance
// probe the classification is the plain one.
describe("classifyAvailabilityCounts with maintenance", () => {
  test("no maintenance probe keeps the plain classification", () => {
    expect(classifyAvailabilityCounts(50, 60, 99.9, 99, 0, 0)).toBe("down");
  });

  test("a slot measured only during maintenance is maintenance, not no data", () => {
    expect(classifyAvailabilityCounts(0, 0, 99.9, 99, 3, 2)).toBe("maintenance");
  });

  test("failures only during maintenance render maintenance", () => {
    expect(classifyAvailabilityCounts(60, 60, 99.9, 99, 5, 2)).toBe(
      "maintenance",
    );
  });

  test("maintenance without failures stays up", () => {
    expect(classifyAvailabilityCounts(60, 60, 99.9, 99, 5, 0)).toBe("up");
  });

  test("an outage outside the window keeps its red", () => {
    expect(classifyAvailabilityCounts(50, 60, 99.9, 99, 5, 5)).toBe("down");
  });
});

describe("availabilityFill", () => {
  test("gives no-data the muted treatment and everything else a solid colour", () => {
    expect(availabilityFill("noData").opacity).toBeLessThan(1);
    expect(availabilityFill(undefined).opacity).toBeLessThan(1);
    for (const status of ["up", "degraded", "down"] as const) {
      expect(availabilityFill(status).opacity).toBe(1);
    }
    const fills = (["up", "degraded", "down", "noData"] as const).map(
      (s) => availabilityFill(s).fill,
    );
    expect(new Set(fills).size).toBe(4);
  });
});

describe("formatAvailabilityPct", () => {
  test("keeps a near-perfect number distinguishable from a perfect one", () => {
    expect(formatAvailabilityPct(100)).toBe("100%");
    expect(formatAvailabilityPct(99.95)).toBe("99.95%");
    expect(formatAvailabilityPct(90)).toBe("90.0%");
  });

  test("returns null for absent data rather than a fabricated number", () => {
    expect(formatAvailabilityPct(undefined)).toBeNull();
    expect(formatAvailabilityPct(Number.NaN)).toBeNull();
  });
});

describe("isPartiallyMeasured", () => {
  test("flags a bucket whose probes fell well short of the expectation", () => {
    expect(isPartiallyMeasured({ coveragePct: 67 })).toBe(true);
    expect(isPartiallyMeasured({ coveragePct: 0 })).toBe(true);
  });

  test("stays quiet for a fully measured bucket or an older server", () => {
    expect(isPartiallyMeasured({ coveragePct: 100 })).toBe(false);
    expect(isPartiallyMeasured({ coveragePct: 95 })).toBe(false);
    expect(isPartiallyMeasured({})).toBe(false);
  });
});
