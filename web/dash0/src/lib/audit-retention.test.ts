import { describe, expect, it } from "vitest";
import {
  periodCovered,
  retentionHorizon,
  retentionMode,
  retentionPresets,
  retentionRequestValue,
} from "./audit-retention";

describe("audit retention", () => {
  it("offers an input only when the server allows a raise", () => {
    expect(retentionMode(0, 1095)).toBe("forever");
    expect(retentionMode(365, 365)).toBe("fixed");
    expect(retentionMode(365, 200)).toBe("fixed");
    expect(retentionMode(365, 1095)).toBe("raisable");
  });

  it("caps the presets by the maximum", () => {
    expect(retentionPresets(365, 1095)).toEqual([365, 730, 1095]);
    expect(retentionPresets(365, 800)).toEqual([365, 730]);
    expect(retentionPresets(400, 1095)).toEqual([730, 1095]);
  });

  it("sends 0 to go back to the server window", () => {
    expect(retentionRequestValue(365, 365)).toBe(0);
    expect(retentionRequestValue(730, 365)).toBe(730);
  });

  it("computes the horizon", () => {
    const now = new Date(2026, 11, 16, 9);
    expect(retentionHorizon(0, now)).toBeNull();
    expect(retentionHorizon(10, now)?.getDate()).toBe(6);
  });

  it("tells whether a period's audit log is complete", () => {
    const now = new Date(2026, 11, 16, 9);
    expect(periodCovered("2026-01-01", 730, now)).toBe(true);
    expect(periodCovered("2025-01-01", 365, now)).toBe(false);
    expect(periodCovered("2020-01-01", 0, now)).toBe(true);
    expect(periodCovered("", 30, now)).toBe(true);
  });
});
