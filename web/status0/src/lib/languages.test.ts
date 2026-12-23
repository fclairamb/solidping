import { describe, expect, it } from "bun:test";
import { LANGUAGES, resolveLang, supportedLanguage } from "./languages";

// The status-page half of the contract pinned by the server's i18n.Normalize
// and dash0's lib/languages.ts: the same tags must resolve to the same codes,
// because `?lang=` and the page's configured language both flow through here.
describe("supportedLanguage", () => {
  it.each([
    ["en", "en"],
    ["fr", "fr"],
    ["de", "de"],
    ["es", "es"],
    ["zh", "zh"],
    ["ru", "ru"],
    ["pl", "pl"],
    ["pl-PL", "pl"],
    ["ja", "ja"],
    ["ja-JP", "ja"],
    ["ko", "ko"],
    ["ko-KR", "ko"],
    ["it", "it"],
    ["it-IT", "it"],
    ["uk", "uk"],
    ["uk-UA", "uk"],
    ["ru-BY", "ru"],
    ["zh-Hans", "zh"],
    ["zh-Hant-TW", "zh"],
    ["fr-CA", "fr"],
    ["fr_FR", "fr"],
    [" de-AT ", "de"],
    ["en-US", "en"],
    ["es-419", "es"],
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
    ["pt-BR-x-lax", "pt-BR"],
  ])("%s resolves to %s", (tag, want) => {
    expect(supportedLanguage(tag)).toBe(want);
  });

  it.each([[""], ["  "], ["sv"], ["tlh"], ["-fr"], ["123"], ["a-b-c"]])(
    "%s is not a shipped language",
    (tag) => {
      expect(supportedLanguage(tag)).toBeNull();
    },
  );
});

describe("resolveLang", () => {
  it("falls back to English", () => {
    expect(resolveLang("sv-SE")).toBe("en");
    expect(resolveLang(undefined)).toBe("en");
  });

  it("returns the shipped code for every shipped tag", () => {
    for (const { code } of LANGUAGES) {
      expect(resolveLang(code)).toBe(code);
    }
  });
});

describe("LANGUAGES", () => {
  it("ships the server's codes, Portuguese as two variants", () => {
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
});
