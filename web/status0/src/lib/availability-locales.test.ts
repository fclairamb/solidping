import { describe, expect, test } from "bun:test";

// Every status0 locale must carry the availability-bar summary / sr-only
// data-table keys: a missing key in one catalog falls back to English there,
// which silently half-translates the accessible alternative. This test keeps
// the 13 catalogs at key parity for the keys the availability bar renders.
import de from "../locales/de/status.json";
import en from "../locales/en/status.json";
import es from "../locales/es/status.json";
import fr from "../locales/fr/status.json";
import it from "../locales/it/status.json";
import ja from "../locales/ja/status.json";
import ko from "../locales/ko/status.json";
import pl from "../locales/pl/status.json";
import ptBr from "../locales/pt-BR/status.json";
import ptPt from "../locales/pt-PT/status.json";
import ru from "../locales/ru/status.json";
import uk from "../locales/uk/status.json";
import zh from "../locales/zh/status.json";

const CATALOGS: Record<string, Record<string, unknown>> = {
  de,
  en,
  es,
  fr,
  it,
  ja,
  ko,
  pl,
  "pt-BR": ptBr,
  "pt-PT": ptPt,
  ru,
  uk,
  zh,
};

const AVAILABILITY_KEYS = [
  "availabilityBarSummary",
  "availabilityBarSummaryHourly",
  "availabilityBarSummaryNoData",
  "availabilityHistoryCaption",
  "availabilityTableDate",
  "availabilityTableStatus",
  "availabilityTableUptime",
];

describe("availability i18n parity", () => {
  test("every locale carries non-empty availability keys", () => {
    for (const [locale, catalog] of Object.entries(CATALOGS)) {
      for (const key of AVAILABILITY_KEYS) {
        expect(
          typeof catalog[key] === "string" && (catalog[key] as string).length > 0,
          `${locale} is missing or has an empty ${key}`,
        ).toBe(true);
      }
    }
  });

  test("all locale catalogs share the same key set", () => {
    const enKeys = Object.keys(en).sort();
    for (const [locale, catalog] of Object.entries(CATALOGS)) {
      expect(Object.keys(catalog).sort(), locale).toEqual(enKeys);
    }
  });
});
