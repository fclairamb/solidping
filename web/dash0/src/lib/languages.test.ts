import { describe, expect, it } from "vitest";
import { LANGUAGES, resolveLang, supportedLanguage } from "@/lib/languages";

// The dashboard half of the contract pinned by
// server/internal/i18n/i18n_test.go's TestNormalize: the same table, so a tag
// resolves to the same language on both sides. Portuguese ships as two
// regional catalogs and a bare `pt` (or a region we do not ship) is European
// Portuguese.
describe("supportedLanguage", () => {
  it.each([
    ["en", "en"],
    ["fr", "fr"],
    ["de", "de"],
    ["es", "es"],
    ["zh", "zh"],
    ["zh-Hans", "zh"],
    ["zh-Hant-TW", "zh"],
    ["zh-CN", "zh"],
    ["ru", "ru"],
    ["pl", "pl"],
    ["pl-PL", "pl"],
    ["PL", "pl"],
    ["ja", "ja"],
    ["ja-JP", "ja"],
    ["JA", "ja"],
    ["ko", "ko"],
    ["ko-KR", "ko"],
    ["KO", "ko"],
    ["it", "it"],
    ["it-IT", "it"],
    ["IT", "it"],
    ["uk", "uk"],
    ["uk-UA", "uk"],
    ["uk_UA", "uk"],
    ["UK", "uk"],
    ["ru-BY", "ru"],
    ["RU", "ru"],
    ["fr-FR", "fr"],
    ["fr-CA", "fr"],
    ["fr_FR", "fr"],
    ["FR_ca", "fr"],
    [" de-AT ", "de"],
    ["en-US", "en"],
    ["es-419", "es"],
    ["EN", "en"],
    ["pt-BR", "pt-BR"],
    ["pt-br", "pt-BR"],
    ["pt_BR", "pt-BR"],
    ["PT_br", "pt-BR"],
    ["pt-PT", "pt-PT"],
    ["pt_PT", "pt-PT"],
    ["pt", "pt-PT"],
    ["PT", "pt-PT"],
    ["pt-AO", "pt-PT"],
    ["pt-MZ", "pt-PT"],
    ["pt-GQ", "pt-PT"],
    ["pt-BR-x-lax", "pt-BR"],
    ["pt-PT-x-lax", "pt-PT"],
  ])("%s resolves to %s", (tag, want) => {
    expect(supportedLanguage(tag)).toBe(want);
  });

  it.each([[""], ["  "], ["sv"], ["tlh"], ["-fr"], ["french"], ["123"]])(
    "%s is not a shipped language",
    (tag) => {
      expect(supportedLanguage(tag)).toBeNull();
    },
  );

  it("has no null input crash", () => {
    expect(supportedLanguage(null)).toBeNull();
    expect(supportedLanguage(undefined)).toBeNull();
  });
});

describe("resolveLang", () => {
  it("falls back to English", () => {
    expect(resolveLang("sv-SE")).toBe("en");
    expect(resolveLang(null)).toBe("en");
  });

  it("returns the shipped code for every shipped tag", () => {
    for (const { code } of LANGUAGES) {
      expect(resolveLang(code)).toBe(code);
    }
  });
});

describe("LANGUAGES", () => {
  it("ships exactly the codes the server writes emails in", () => {
    expect(LANGUAGES.map((l) => l.code)).toEqual([
      "en",
      "fr",
      "de",
      "es",
      "zh",
      "ru",
      "pl",
      "ja",
      "ko",
      "it",
      "uk",
      "pt-BR",
      "pt-PT",
    ]);
  });

  it("names each language in itself (endonyms, never translated)", () => {
    expect(LANGUAGES.find((l) => l.code === "ru")?.label).toBe("Русский");
    expect(LANGUAGES.find((l) => l.code === "pl")?.label).toBe("Polski");
    expect(LANGUAGES.find((l) => l.code === "ja")?.label).toBe("日本語");
    expect(LANGUAGES.find((l) => l.code === "ko")?.label).toBe("한국어");
    expect(LANGUAGES.find((l) => l.code === "it")?.label).toBe("Italiano");
    expect(LANGUAGES.find((l) => l.code === "uk")?.label).toBe("Українська");
    expect(LANGUAGES.find((l) => l.code === "pt-BR")?.label).toBe("Português (Brasil)");
    expect(LANGUAGES.find((l) => l.code === "pt-PT")?.label).toBe("Português (Portugal)");
  });
});
