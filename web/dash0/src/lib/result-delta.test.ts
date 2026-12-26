import { describe, expect, it } from "vitest";
import { applyDelta, planDelta, type HeldWindow } from "./result-delta";

const NOW = Date.UTC(2026, 7, 22, 12, 0, 0);
const MINUTE = 60_000;
const HOUR = 60 * MINUTE;

const iso = (ms: number) => new Date(ms).toISOString();

interface Row {
  uid: string;
  periodStart: string;
}

/** One raw row a minute, the newest one a minute old. */
function rows(count: number): Row[] {
  return Array.from({ length: count }, (_, i) => ({
    uid: `r-${i + 1}`,
    periodStart: iso(NOW - (i + 1) * MINUTE),
  }));
}

function held(overrides: Partial<HeldWindow<Row>> = {}): HeldWindow<Row> {
  return {
    window: { periodType: "raw", periodStartAfter: iso(NOW - HOUR) },
    data: rows(60),
    loadedAt: NOW - MINUTE,
    updatedAt: NOW - MINUTE,
    ...overrides,
  };
}

const target = { periodType: "raw", periodStartAfter: iso(NOW - HOUR) };

describe("planDelta", () => {
  it("asks for the last minutes only, and keeps the rest", () => {
    const plan = planDelta([held()], target, NOW)!;

    expect(plan.from).toBe(iso(NOW - 6 * MINUTE));
    expect(plan.expected).toHaveLength(6);
    expect(plan.kept).toHaveLength(54);
  });

  it("reuses the window of a minute ago, without the rows that slid out", () => {
    const slid = { ...target, periodStartAfter: iso(NOW - 59 * MINUTE) };
    const plan = planDelta([held()], slid, NOW)!;

    expect(plan.kept.length + plan.expected.length).toBe(59);
  });

  it("reuses a closed window that slid forward", () => {
    const closed = (from: number, to: number) => ({
      periodType: "raw",
      periodStartAfter: iso(from),
      periodEndBefore: iso(to),
    });
    const previous = held({ window: closed(NOW - HOUR, NOW) });

    expect(planDelta([previous], closed(NOW - 59 * MINUTE, NOW + MINUTE), NOW)).toBeDefined();
    // Not backward: the older rows it needs are not held.
    expect(planDelta([previous], closed(NOW - 61 * MINUTE, NOW), NOW)).toBeUndefined();
    // Nor an earlier end: rows held past it do not belong in the window.
    expect(planDelta([previous], closed(NOW - HOUR, NOW - MINUTE), NOW)).toBeUndefined();
    // Nor an open window from a closed one.
    expect(planDelta([previous], target, NOW)).toBeUndefined();
  });

  it("goes back three hours for rollups, whose regions can lag", () => {
    const buckets = Array.from({ length: 24 }, (_, i) => ({
      uid: `h-${i}`,
      periodStart: iso(NOW - (i + 1) * HOUR),
    }));
    const window = { periodType: "hour", periodStartAfter: iso(NOW - 24 * HOUR) };
    const plan = planDelta([held({ window, data: buckets })], window, NOW)!;

    expect(plan.from).toBe(iso(NOW - 4 * HOUR));
  });

  it("loads the window whole when nothing usable is held", () => {
    expect(planDelta<Row>([], target, NOW)).toBeUndefined();
    expect(planDelta([held({ data: [] })], target, NOW)).toBeUndefined();
    expect(planDelta([held({ loadedAt: undefined })], target, NOW)).toBeUndefined();
    expect(planDelta([held({ loadedAt: NOW - 10 * MINUTE })], target, NOW)).toBeUndefined();
  });
});

describe("applyDelta", () => {
  const plan = planDelta([held()], target, NOW)!;

  it("adds the new rows, newest first, and keeps the time of the full load", () => {
    const fresh = { uid: "r-0", periodStart: iso(NOW) };
    const refreshed = applyDelta(plan, [fresh, ...plan.expected])!;

    expect(refreshed.data.map((r) => r.uid)).toEqual(["r-0", ...rows(60).map((r) => r.uid)]);
    expect(refreshed.loadedAt).toBe(NOW - MINUTE);
  });

  it("gives up when a row held is gone (history reset, compaction)", () => {
    expect(applyDelta(plan, [])).toBeUndefined();
    expect(applyDelta(plan, plan.expected.slice(1))).toBeUndefined();
  });
});
