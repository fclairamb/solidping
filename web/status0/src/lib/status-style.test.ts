import { describe, expect, test } from "bun:test";
import { IMPACT_LEVELS, impactStatus, statusStyle } from "./status-style";

describe("impactStatus (spec 2026-12-03-03)", () => {
  test("maps each declared impact onto the status it renders as", () => {
    expect(impactStatus("degraded_performance")).toBe("degraded");
    expect(impactStatus("partial_outage")).toBe("partial");
    expect(impactStatus("major_outage")).toBe("down");
    expect(impactStatus("operational")).toBe("operational");
    expect(impactStatus(undefined)).toBe("operational");
  });

  test("partial outage has its own orange, between amber and red", () => {
    const partial = statusStyle("partial");
    expect(partial.color).toBe("bg-status-partial");
    expect(partial.labelKey).toBe("partialOutage");
    expect(partial.isDown).toBe(false);
  });

  test("the legend lists the four levels, mildest first", () => {
    expect([...IMPACT_LEVELS]).toEqual([
      "operational",
      "degraded_performance",
      "partial_outage",
      "major_outage",
    ]);
  });
});
