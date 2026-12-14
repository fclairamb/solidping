import { describe, expect, it } from "vitest";

import {
  SHOWCASE_LOCALES,
  browserLocaleTag,
  localeSubdir,
  parseShowcaseLocale,
  showcaseCaptions,
  showcaseContent,
} from "./locale";

describe("parseShowcaseLocale", () => {
  it("defaults to English", () => {
    expect(parseShowcaseLocale(undefined)).toBe("en");
    expect(parseShowcaseLocale("")).toBe("en");
  });

  it("accepts every dashboard language, case-insensitively", () => {
    expect(parseShowcaseLocale("fr")).toBe("fr");
    expect(parseShowcaseLocale(" DE ")).toBe("de");
    expect(parseShowcaseLocale("pt-br")).toBe("pt-BR");
  });

  it("refuses an unknown language rather than filming English", () => {
    expect(() => parseShowcaseLocale("it")).toThrow(/SHOWCASE_LOCALE/);
    expect(() => parseShowcaseLocale("fr-FR")).toThrow(/SHOWCASE_LOCALE/);
  });
});

describe("browserLocaleTag / localeSubdir", () => {
  it("maps to a region tag the dashboard resolves back to the same language", () => {
    for (const locale of SHOWCASE_LOCALES) {
      expect(browserLocaleTag(locale).startsWith(locale.split("-")[0])).toBe(true);
      if (locale.includes("-")) expect(browserLocaleTag(locale)).toBe(locale);
    }
  });

  it("keeps English stills at the flat, already-published paths", () => {
    expect(localeSubdir("en")).toBe("");
    expect(localeSubdir("fr")).toBe("fr");
  });
});

describe("showcaseContent", () => {
  it("keeps the English content the published cut was filmed with", () => {
    const en = showcaseContent("en");
    expect(en.demoChecks.map((c) => c.name)).toEqual([
      "Marketing site",
      "Docs site",
      "Checkout API",
    ]);
    expect(en.featured).toEqual({
      name: "Production API",
      url: "https://solidping.io/api/mgmt/health",
    });
    expect(en.userName).toBe("Alex Rivera");
  });

  it("localizes names but never URLs", () => {
    const en = showcaseContent("en");
    for (const locale of SHOWCASE_LOCALES.filter((l) => l !== "en")) {
      const c = showcaseContent(locale);
      expect(c.demoChecks.map((d) => d.config.url)).toEqual(
        en.demoChecks.map((d) => d.config.url),
      );
      expect(c.featured.url).toBe(en.featured.url);
      expect(c.featured.name).not.toBe(en.featured.name);
      expect(new Set(c.demoChecks.map((d) => d.name)).size).toBe(3);
    }
  });
});

describe("showcaseCaptions", () => {
  it("keeps the English captions the published cut always had", () => {
    const en = showcaseCaptions("en");
    expect([en.run, en.login, en.check, en.results]).toEqual([
      "Run it",
      "First login",
      "First check",
      "First results",
    ]);
    expect(en.speed(4)).toBe("4× speed");
  });

  it("translates every caption, and the speed tag names the factor", () => {
    const en = showcaseCaptions("en");
    for (const locale of SHOWCASE_LOCALES.filter((l) => l !== "en")) {
      const c = showcaseCaptions(locale);
      for (const key of ["run", "login", "check", "results"] as const) {
        expect(c[key]).not.toBe(en[key]);
      }
      expect(new Set([c.run, c.login, c.check, c.results]).size).toBe(4);
      expect(c.speed(3)).toContain("3");
      expect(c.speed(3)).not.toBe(en.speed(3));
    }
  });
});
