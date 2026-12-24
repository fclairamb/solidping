import { describe, expect, it } from "bun:test";
import enStatus from "./locales/en/status.json";
import frStatus from "./locales/fr/status.json";
import deStatus from "./locales/de/status.json";
import esStatus from "./locales/es/status.json";
import zhStatus from "./locales/zh/status.json";
import ruStatus from "./locales/ru/status.json";
import plStatus from "./locales/pl/status.json";
import jaStatus from "./locales/ja/status.json";
import koStatus from "./locales/ko/status.json";
import itStatus from "./locales/it/status.json";
import ukStatus from "./locales/uk/status.json";
import ptBRStatus from "./locales/pt-BR/status.json";
import ptPTStatus from "./locales/pt-PT/status.json";

/**
 * status0 ships one status.json per locale with no fallback chain beyond
 * English, so a key added to one file but missed in another silently shows
 * English (or the raw key) to that locale's readers. Every new key must land
 * in all 13 catalogs; this pins key parity against the English set — the
 * union, not a hand-list, so a future key cannot be forgotten here either.
 */
const CATALOGS: Record<string, object> = {
  en: enStatus,
  fr: frStatus,
  de: deStatus,
  es: esStatus,
  zh: zhStatus,
  ru: ruStatus,
  pl: plStatus,
  ja: jaStatus,
  ko: koStatus,
  it: itStatus,
  uk: ukStatus,
  "pt-BR": ptBRStatus,
  "pt-PT": ptPTStatus,
};

const enKeys = new Set(Object.keys(enStatus));

describe("status.json locale key parity", () => {
  it("has 13 catalogs", () => {
    expect(Object.keys(CATALOGS).length).toBe(13);
  });

  for (const [locale, catalog] of Object.entries(CATALOGS)) {
    if (locale === "en") continue;
    it(`${locale} has every English key`, () => {
      const keys = new Set(Object.keys(catalog));
      const missing = [...enKeys].filter((k) => !keys.has(k));
      expect(missing).toEqual([]);
    });
    it(`${locale} has no key English lacks`, () => {
      const keys = Object.keys(catalog);
      const extra = keys.filter((k) => !enKeys.has(k));
      expect(extra).toEqual([]);
    });
  }
});
