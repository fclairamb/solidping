import { describe, expect, it } from "vitest";
import { parseThemeJson, serializeTheme } from "./status-page-theme-json";
import { STATUS_PAGE_THEME_PRESETS } from "./status-page-themes";

describe("status page theme JSON", () => {
  it.each(STATUS_PAGE_THEME_PRESETS)("$name survives an export and an import", ({ theme }) => {
    expect(parseThemeJson(serializeTheme(theme))).toEqual({ theme });
  });

  it("lowercases colors, drops nulls and keeps a partial theme partial", () => {
    expect(
      parseThemeJson('{"radius":0,"light":{"brand":"#AABBCC","card":null},"dark":null}'),
    ).toEqual({ theme: { radius: 0, light: { brand: "#aabbcc" } } });
  });

  it("reports every invalid field at once", () => {
    const text = JSON.stringify({
      name: "Acme",
      radius: 25,
      light: { brand: "navy", constructor: "#112233", card: "#ffffff" },
      dark: [],
    });
    expect(parseThemeJson(text).errors).toEqual([
      { code: "unknown", field: "name" },
      { code: "radius", field: "radius" },
      { code: "color", field: "light.brand" },
      { code: "unknown", field: "light.constructor" },
      { code: "object", field: "dark" },
    ]);
  });

  it.each([-1, 1.5, "10"])("rejects the radius %j", (radius) => {
    expect(parseThemeJson(JSON.stringify({ radius })).errors).toEqual([
      { code: "radius", field: "radius" },
    ]);
  });

  it.each(["", "not json", "[]", "null", '"#112233"'])("rejects the document %j", (text) => {
    expect(parseThemeJson(text).errors).toEqual([{ code: "json" }]);
  });

  it.each(["{}", '{"light":{}}'])("rejects %s, which sets nothing", (text) => {
    expect(parseThemeJson(text).errors).toEqual([{ code: "empty" }]);
  });
});
