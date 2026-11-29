import { describe, expect, it } from "vitest";
import { adaptiveFormat, computeTicks } from "./response-time-chart";

const H = 3_600_000;
const point = (ts: number) => ({ ts, durationMs: 10, status: "up" }) as never;

describe("computeTicks on a zoomed past window", () => {
  const from = Date.UTC(2026, 10, 20, 1);
  const to = from + 2 * H;

  it("ends at the window end with dense data", () => {
    const data = Array.from({ length: 120 }, (_, i) =>
      point(from + i * 60_000),
    );
    const ticks = computeTicks(from, to, data);
    expect(ticks[0]).toBe(from);
    expect(ticks[ticks.length - 1]).toBe(to);
  });

  it("ends at the window end with sparse data", () => {
    const ticks = computeTicks(from, to, [
      point(from + 600_000),
      point(from + 900_000),
    ]);
    expect(Math.max(...ticks)).toBe(to);
  });

  it("never goes past the window end when a point lies after it", () => {
    const ticks = computeTicks(from, to, [
      point(from + 600_000),
      point(to + H),
    ]);
    expect(Math.max(...ticks)).toBeLessThanOrEqual(to);
    expect(Math.min(...ticks)).toBeGreaterThanOrEqual(from);
  });
});

describe("shared tick helper on a multi-day window", () => {
  it("gives distinct labels over 4 days and keeps the window as domain", () => {
    const from = Date.UTC(2026, 10, 20);
    const to = from + 4 * 24 * H;
    // data covers only a small part of the window
    const ticks = computeTicks(from, to, [
      point(from + 30 * H),
      point(from + 31 * H),
      point(from + 50 * H),
    ]);
    expect(ticks[0]).toBe(from);
    expect(ticks[ticks.length - 1]).toBe(to);
    const labels = ticks.map((t) => adaptiveFormat(t, to - from, undefined as never));
    expect(new Set(labels).size).toBe(labels.length);
  });
});
