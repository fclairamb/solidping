import { afterEach, describe, expect, it } from "vitest";
import i18n, { localeLoaders } from "./i18n";
import frCommon from "./locales/fr/common.json";

describe("lazy locales", () => {
  afterEach(async () => {
    await i18n.changeLanguage("en");
  });

  it("changeLanguage('fr') resolves with French strings available", async () => {
    await i18n.changeLanguage("fr");
    expect(i18n.language).toBe("fr");
    expect(i18n.getResourceBundle("fr", "common")).toEqual(frCommon);
  });

  it("changeLanguage('zh') loads the Simplified Chinese chunk", async () => {
    await i18n.changeLanguage("zh");
    expect(i18n.language).toBe("zh");
    expect(i18n.getResourceBundle("zh", "common")).toBeDefined();
  });

  it("changeLanguage('ru') loads the Russian chunk", async () => {
    await i18n.changeLanguage("ru");
    expect(i18n.language).toBe("ru");
    expect(i18n.getResourceBundle("ru", "common")).toBeDefined();
  });

  it("changeLanguage('pl') loads the Polish chunk", async () => {
    await i18n.changeLanguage("pl");
    expect(i18n.language).toBe("pl");
    expect(i18n.getResourceBundle("pl", "common")).toBeDefined();
  });

  it("changeLanguage('ja') loads the Japanese chunk", async () => {
    await i18n.changeLanguage("ja");
    expect(i18n.language).toBe("ja");
    expect(i18n.getResourceBundle("ja", "common")).toBeDefined();
  });

  it("changeLanguage('ko') loads the Korean chunk", async () => {
    await i18n.changeLanguage("ko");
    expect(i18n.language).toBe("ko");
    expect(i18n.getResourceBundle("ko", "common")).toBeDefined();
  });

  it("changeLanguage('it') loads the Italian chunk", async () => {
    await i18n.changeLanguage("it");
    expect(i18n.language).toBe("it");
    expect(i18n.getResourceBundle("it", "common")).toBeDefined();
  });

  it("changeLanguage('uk') loads the Ukrainian chunk", async () => {
    await i18n.changeLanguage("uk");
    expect(i18n.language).toBe("uk");
    expect(i18n.getResourceBundle("uk", "common")).toBeDefined();
  });

  it("changeLanguage('pt-BR') loads the Brazilian chunk", async () => {
    await i18n.changeLanguage("pt-BR");
    expect(i18n.language).toBe("pt-BR");
    expect(i18n.getResourceBundle("pt-BR", "common")).toBeDefined();
  });

  it("changeLanguage('pt') resolves to the pt-PT chunk", async () => {
    await i18n.changeLanguage("pt");
    expect(i18n.language).toBe("pt-PT");
    expect(i18n.resolvedLanguage).toBe("pt-PT");
    expect(i18n.getResourceBundle("pt-PT", "common")).toBeDefined();
  });

  it("changeLanguage('pt_br') ends on pt-BR with its bundle", async () => {
    await i18n.changeLanguage("pt_br");
    expect(i18n.language).toBe("pt-BR");
    expect(i18n.resolvedLanguage).toBe("pt-BR");
    expect(i18n.getResourceBundle("pt-BR", "common")).toBeDefined();
  });

  it("changeLanguage('fr-CA') still ends on fr", async () => {
    await i18n.changeLanguage("fr-CA");
    expect(i18n.language).toBe("fr");
    expect(i18n.getResourceBundle("fr", "common")).toEqual(frCommon);
  });

  it("changeLanguage with an unsupported tag keeps the current language", async () => {
    await i18n.changeLanguage("sv");
    expect(i18n.language).toBe("en");
  });

  it("falls back to English for an unknown language", async () => {
    await i18n.changeLanguage("xx");
    expect(i18n.t("actions.save", { ns: "common", defaultValue: "" })).toBe(
      i18n.getFixedT("en", "common")("actions.save", { defaultValue: "" }),
    );
  });

  it("keeps the current language when the chunk fails to load", async () => {
    const original = localeLoaders.de;
    localeLoaders.de = () => Promise.reject(new Error("chunk failed"));
    try {
      await expect(i18n.changeLanguage("de")).rejects.toThrow("chunk failed");
      expect(i18n.language).toBe("en");
    } finally {
      localeLoaders.de = original;
    }
  });
});
