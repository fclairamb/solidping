import { describe, expect, it } from "bun:test";
import i18next from "i18next";
import { i18nOptions } from "./i18n";

/**
 * Boots a throwaway i18next with the exact options the app initialises with and
 * asks for a translated string. `t()` returning the raw key or the English text
 * is the failure mode this guards: nothing throws, the page just shows English.
 *
 * Regression: `nonExplicitSupportedLngs: true` made i18next look a regional tag
 * up under its base language ("pt-BR" -> "pt"), which has no resource, so every
 * Portuguese visitor silently got English.
 */
async function translate(lng: string, key = "operational"): Promise<string> {
  const instance = i18next.createInstance();
  await instance.init({
    ...i18nOptions,
    lng,
    // The detector reads window.location/localStorage; in a bun test there is
    // no DOM, so pass the language explicitly and skip detection.
    detection: undefined,
  });
  return instance.t(key);
}

describe("status0 i18n", () => {
  it("renders Portuguese for pt-BR", async () => {
    expect(await translate("pt-BR")).toBe("Operacional");
  });

  it("renders Portuguese for pt-PT", async () => {
    expect(await translate("pt-PT")).toBe("Operacional");
  });

  it("maps a bare pt to pt-PT through the detector conversion", async () => {
    const convert = i18nOptions.detection?.convertDetectedLanguage;
    expect(typeof convert).toBe("function");
    const resolved =
      typeof convert === "function" ? (convert as (l: string) => string)("pt") : "pt";
    expect(resolved).toBe("pt-PT");
    expect(await translate(resolved)).toBe("Operacional");
  });

  it("canonicalises pt-br and pt-AO before i18next sees them", async () => {
    const convert = i18nOptions.detection?.convertDetectedLanguage as (
      l: string,
    ) => string;
    expect(convert("pt-br")).toBe("pt-BR");
    expect(convert("pt_BR")).toBe("pt-BR");
    expect(convert("pt-AO")).toBe("pt-PT");
    expect(convert("fr-CA")).toBe("fr");
    expect(convert("not a tag")).toBe("en");
  });

  it("keeps the other languages working", async () => {
    expect(await translate("fr")).toBe("Opérationnel");
    expect(await translate("de")).toBe("Betriebsbereit");
    expect(await translate("en")).toBe("Operational");
  });

  it("renders Russian for ru", async () => {
    expect(await translate("ru")).toBe("Работает");
  });

  it("renders Polish for pl", async () => {
    expect(await translate("pl")).toBe("Działa");
  });

  it("renders Japanese for ja", async () => {
    expect(await translate("ja")).toBe("正常");
  });

  it("renders Korean for ko", async () => {
    expect(await translate("ko")).toBe("정상");
  });

  it("renders Italian for it", async () => {
    expect(await translate("it")).toBe("Operativo");
  });

  it("renders Ukrainian for uk", async () => {
    expect(await translate("uk")).toBe("Працює");
  });

  it("falls back to English for a language it does not ship", async () => {
    expect(await translate("sv-SE")).toBe("Operational");
  });
});
