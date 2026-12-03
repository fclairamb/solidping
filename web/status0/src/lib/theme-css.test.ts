import { describe, expect, test } from "bun:test";
import { foregroundFor, themeToCss } from "./theme-css";

/** The body of the first block whose selector line equals `selector`. */
function block(css: string, selector: string): string {
  const start = css.indexOf(`${selector} {`);
  if (start < 0) return "";
  return css.slice(start, css.indexOf("}", start));
}

const LIGHT = ":root:where(:not(.dark))";

describe("themeToCss", () => {
  test("an absent or empty theme renders nothing", () => {
    expect(themeToCss(undefined)).toBe("");
    expect(themeToCss(null)).toBe("");
    expect(themeToCss({})).toBe("");
    expect(themeToCss({ light: {}, dark: {} })).toBe("");
  });

  test("a light-only surface token is absent from the dark block", () => {
    const css = themeToCss({ light: { background: "#fafafa", card: "#ffffff" } });
    expect(block(css, LIGHT)).toContain("--background: #fafafa;");
    expect(block(css, ".dark")).not.toContain("--background");
    expect(block(css, ".dark")).not.toContain("--card");
  });

  test("a light-only accent token is present in both blocks", () => {
    const css = themeToCss({ light: { brand: "#aa0000", statusOk: "#00aa00" } });
    expect(block(css, LIGHT)).toContain("--brand: #aa0000;");
    expect(block(css, ".dark")).toContain("--brand: #aa0000;");
    expect(block(css, ".dark")).toContain("--status-ok: #00aa00;");
  });

  test("a dark accent wins over the light one in dark", () => {
    const css = themeToCss({ light: { brand: "#aa0000" }, dark: { brand: "#ff8888" } });
    expect(block(css, ".dark")).toContain("--brand: #ff8888;");
    expect(block(css, ".dark")).not.toContain("#aa0000");
  });

  test("primary derives gradient, ring, chart-1 and its foregrounds", () => {
    const css = themeToCss({ light: { primary: "#ffee00" }, dark: { primary: "#102030" } });
    const light = block(css, LIGHT);
    expect(light).toContain("--primary: #ffee00;");
    expect(light).toContain("--primary-gradient: #ffee00;");
    expect(light).toContain("--ring: #ffee00;");
    expect(light).toContain("--chart-1: #ffee00;");
    expect(light).toContain("--primary-foreground: #000000;");
    expect(light).toContain("--gradient-foreground: #000000;");
    const dark = block(css, ".dark");
    expect(dark).toContain("--primary-foreground: #ffffff;");
    expect(dark).toContain("--gradient-foreground: #ffffff;");
  });

  test("brand gets a black or white foreground by luminance", () => {
    expect(block(themeToCss({ light: { brand: "#ffffff" } }), LIGHT)).toContain("--brand-foreground: #000000;");
    expect(block(themeToCss({ light: { brand: "#000000" } }), LIGHT)).toContain("--brand-foreground: #ffffff;");
  });

  test("popover follows card and cardForeground", () => {
    const light = block(themeToCss({ light: { card: "#eeeeee", cardForeground: "#111111" } }), LIGHT);
    expect(light).toContain("--card: #eeeeee;");
    expect(light).toContain("--popover: #eeeeee;");
    expect(light).toContain("--card-foreground: #111111;");
    expect(light).toContain("--popover-foreground: #111111;");
  });

  test("status colors derive a color-mix foreground", () => {
    const light = block(themeToCss({ light: { statusError: "#cc0000" } }), LIGHT);
    expect(light).toContain("--status-error: #cc0000;");
    expect(light).toContain("--status-error-foreground: color-mix(in oklab, var(--status-error) 45%, var(--foreground));");
  });

  test("the partial outage color is themable (spec 2026-12-03-03)", () => {
    const css = themeToCss({ light: { statusPartial: "#ff8800" } });
    const light = block(css, LIGHT);
    expect(light).toContain("--status-partial: #ff8800;");
    expect(light).toContain("--status-partial-foreground:");
    // An accent: a light-only value also applies in dark.
    expect(block(css, ".dark")).toContain("--status-partial: #ff8800;");
  });

  test("radius is emitted in both blocks", () => {
    const css = themeToCss({ radius: 12 });
    expect(block(css, LIGHT)).toContain("--radius: 12px;");
    expect(block(css, ".dark")).toContain("--radius: 12px;");
    expect(themeToCss({ radius: 0 })).toContain("--radius: 0px;");
  });

  test("a value that is not #rrggbb is never emitted", () => {
    expect(themeToCss({ light: { brand: "red; } body { display: none" } })).toBe("");
  });
});

describe("foregroundFor", () => {
  test("black on light colors, white on dark ones", () => {
    expect(foregroundFor("#ffffff")).toBe("#000000");
    expect(foregroundFor("#f0e68c")).toBe("#000000");
    expect(foregroundFor("#000000")).toBe("#ffffff");
    expect(foregroundFor("#1a237e")).toBe("#ffffff");
  });
});
