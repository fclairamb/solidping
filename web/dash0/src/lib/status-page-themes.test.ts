import { describe, expect, it } from "vitest";
import {
  contrastRatio,
  HEX_COLOR,
  resolveTokens,
  STATUS_PAGE_THEME_PRESETS,
  WCAG_AA,
} from "./status-page-themes";

describe("status page theme presets", () => {
  it("ships 5 or 6 presets with unique ids", () => {
    const ids = STATUS_PAGE_THEME_PRESETS.map((preset) => preset.id);
    expect(ids.length).toBeGreaterThanOrEqual(5);
    expect(ids.length).toBeLessThanOrEqual(6);
    expect(new Set(ids).size).toBe(ids.length);
  });

  it.each(STATUS_PAGE_THEME_PRESETS)("$name: every color is #rrggbb", ({ theme }) => {
    for (const mode of ["light", "dark"] as const) {
      for (const value of Object.values(theme[mode] ?? {})) {
        expect(value).toMatch(HEX_COLOR);
      }
    }
    expect(theme.radius).toBeGreaterThanOrEqual(0);
    expect(theme.radius).toBeLessThanOrEqual(24);
  });

  for (const preset of STATUS_PAGE_THEME_PRESETS) {
    for (const mode of ["light", "dark"] as const) {
      it(`${preset.name} ${mode}: text reads on background and card (WCAG AA)`, () => {
        const t = resolveTokens(preset.theme, mode);
        expect(contrastRatio(t.foreground, t.background)).toBeGreaterThanOrEqual(WCAG_AA);
        expect(contrastRatio(t.cardForeground, t.card)).toBeGreaterThanOrEqual(WCAG_AA);
        expect(contrastRatio(t.foreground, t.card)).toBeGreaterThanOrEqual(WCAG_AA);
      });
    }
  }

  it("rejects a known failing pair and accepts black on white", () => {
    expect(contrastRatio("#777777", "#888888")).toBeLessThan(WCAG_AA);
    expect(contrastRatio("#000000", "#ffffff")).toBeCloseTo(21, 5);
  });

  it("applies the fallbacks: dark accents reuse light, then the built-in color", () => {
    const t = resolveTokens({ light: { brand: "#123456" } }, "dark");
    expect(t.brand).toBe("#123456");
    expect(t.background).toBe("#060a13");
    expect(resolveTokens({ light: { background: "#101010" } }, "dark").background).toBe("#060a13");
  });
});
