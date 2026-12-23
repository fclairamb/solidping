import { describe, test, expect } from "bun:test";
import en from "../locales/en/status.json";
import fr from "../locales/fr/status.json";
import de from "../locales/de/status.json";
import es from "../locales/es/status.json";
import zh from "../locales/zh/status.json";
import ru from "../locales/ru/status.json";
import pl from "../locales/pl/status.json";
import ja from "../locales/ja/status.json";
import ko from "../locales/ko/status.json";
import it from "../locales/it/status.json";
import uk from "../locales/uk/status.json";
import ptBR from "../locales/pt-BR/status.json";
import ptPT from "../locales/pt-PT/status.json";
import { statusStyle } from "./status-style";

/**
 * Locale parity for TV mode (spec 2026-08-29-08).
 *
 * A missing key on a wallboard is not a cosmetic bug: i18next falls back to
 * rendering the raw key, so a French office would find `tv.ongoingFor` in
 * 40-pixel type across the middle of its incident board. The board also has no
 * scrollbar and no one to click "reload" — whatever renders is what the room
 * reads for the rest of the day.
 */

const LOCALES = { fr, de, es, zh, ru, pl, ja, ko, it, uk, "pt-BR": ptBR, "pt-PT": ptPT } as const;

// Plural leaves are compared by BASE key: ru and pl need four categories
// (one/few/many/other) where en ships two (_one/_other), while zh, ja
// and ko keep only _other (Intl.PluralRules has a single "other" category for
// them). A base is a key ending in a CLDR plural suffix.
const PLURAL_SUFFIXES = ["_zero", "_one", "_two", "_few", "_many", "_other"] as const;

function splitPluralSuffix(key: string): [string, string] | null {
  for (const suffix of PLURAL_SUFFIXES) {
    if (key.endsWith(suffix)) return [key.slice(0, -suffix.length), suffix.slice(1)];
  }
  return null;
}

const pluralCategoryCache = new Map<string, Set<string>>();

/** Every plural category `Intl.PluralRules(lang)` produces for realistic
 * counts (0..201 plus a fraction): a language must provide a leaf for each of
 * them, or i18next silently falls back to English for those counts. */
function pluralCategories(lang: string): Set<string> {
  const cached = pluralCategoryCache.get(lang);
  if (cached) return cached;
  const rules = new Intl.PluralRules(lang);
  const cats = new Set<string>();
  for (let n = 0; n <= 201; n++) cats.add(rules.select(n));
  cats.add(rules.select(0.5));
  pluralCategoryCache.set(lang, cats);
  return cats;
}

function flatten(value: unknown, prefix = ""): Map<string, string> {
  const out = new Map<string, string>();

  if (typeof value === "string") {
    out.set(prefix, value);

    return out;
  }

  if (value && typeof value === "object") {
    for (const [key, child] of Object.entries(value)) {
      for (const [k, v] of flatten(child, prefix ? `${prefix}.${key}` : key)) {
        out.set(k, v);
      }
    }
  }

  return out;
}

const enTv = flatten((en as Record<string, unknown>).tv, "tv");

/** Base-key parity: every en plural base must exist in `theirs`, no base may
 * be invented, and every category the language's own CLDR rules produce for
 * realistic counts must have a leaf (ru/pl: one/few/many/other, ja/ko: other only). */
function assertPluralAwareParity(
  enMap: Map<string, string>,
  theirs: Map<string, string>,
  lang: string,
): void {
  const enPlain = new Set<string>();
  const enPluralBases = new Set<string>();
  for (const key of enMap.keys()) {
    const split = splitPluralSuffix(key);
    if (split) enPluralBases.add(split[0]);
    else enPlain.add(key);
  }
  const theirPlain = new Set<string>();
  const theirPluralBases = new Set<string>();
  for (const key of theirs.keys()) {
    const split = splitPluralSuffix(key);
    if (split) theirPluralBases.add(split[0]);
    else theirPlain.add(key);
  }

  expect([...enPlain].filter((key) => !theirPlain.has(key))).toEqual([]);
  expect([...theirPlain].filter((key) => !enPlain.has(key))).toEqual([]);
  expect([...enPluralBases].filter((base) => !theirPluralBases.has(base))).toEqual([]);
  expect([...theirPluralBases].filter((base) => !enPluralBases.has(base))).toEqual([]);

  const required = pluralCategories(lang);
  for (const base of enPluralBases) {
    for (const cat of required) {
      if (theirs.has(`${base}_${cat}`)) continue;
      // A two-category language may use the plain key for the singular (en's
      // `x` + `x_other` shape), which i18next falls back to for count 1.
      if (cat === "one" && required.size === 2 && theirs.has(base)) continue;
      expect.fail(
        `missing the ${cat} form of ${base} (needed by Intl.PluralRules("${lang}"))`,
      );
    }
  }
}

/** A plural leaf whose CLDR category the language never produces (zh has only
 * `other`, so Crowdin drops `_one`) is not rendered and need not exist. */
function isUnusedPluralLeaf(key: string, lang: string): boolean {
  const split = splitPluralSuffix(key);
  return split !== null && !pluralCategories(lang).has(split[1]);
}

/** Placeholders of an extra plural leaf (ru _few/_many) must match the en
 * leaf's placeholders, referenced by the base's en _other leaf. */
function assertExtraLeafPlaceholders(
  enMap: Map<string, string>,
  theirs: Map<string, string>,
): void {
  const baseOf = (key: string) => splitPluralSuffix(key)?.[0] ?? key;
  for (const [key, value] of theirs) {
    if (enMap.has(key)) continue;
    const reference = enMap.get(`${baseOf(key)}_other`);
    if (reference === undefined) continue;
    const wanted = [...reference.matchAll(/\{\{(\w+)\}\}/g)].map((m) => m[1]);
    const got = [...value.matchAll(/\{\{(\w+)\}\}/g)].map((m) => m[1]);
    expect(
      wanted.filter((p) => !got.includes(p)),
      `${key} dropped placeholders`,
    ).toEqual([]);
  }
}

describe("TV mode locale parity", () => {
  test("English defines the keys the board actually renders", () => {
    for (const key of [
      "tv.stale",
      "tv.staleSince",
      "tv.updatedAt",
      "tv.ongoingFor",
      "tv.resolvedAgo",
      "tv.resolvedAgoFor",
      "tv.durationMinutes",
      "tv.durationHoursMinutes",
      "tv.durationDaysHours",
      "tv.noIncidentsRecorded",
      "tv.cycling",
      "tv.affectedTitle",
      "tv.affectedCycling",
      "tv.failingFor",
      "tv.failingSectionFor",
      "tv.lockedTitle",
      "tv.lockedDescription",
      "tv.pickAPageTitle",
      "tv.pickAPageDescription",
      "tv.uptimeWindow.24h",
      "tv.uptimeWindow.7d",
      "tv.uptimeWindow.30d",
      "tv.uptimeWindow.90d",
    ]) {
      expect(enTv.has(key)).toBe(true);
    }

    // Plural forms are how the day counter renders; i18next resolves the
    // suffix itself, so both variants have to exist.
    expect(enTv.has("tv.daysSinceLastIncident_one")).toBe(true);
    expect(enTv.has("tv.daysSinceLastIncident_other")).toBe(true);

    // The headline's cause line (spec 2026-09-02-05). Same plural mechanics,
    // and the key it would render raw is 20 characters wide on a wallboard.
    expect(enTv.has("tv.incidentDriven_one")).toBe(true);
    expect(enTv.has("tv.incidentDriven_other")).toBe(true);
    expect(enTv.has("tv.incidentDrivenImpaired_one")).toBe(true);
    expect(enTv.has("tv.incidentDrivenImpaired_other")).toBe(true);
  });

  for (const [name, locale] of Object.entries(LOCALES)) {
    test(`${name} defines every key English does`, () => {
      const theirs = flatten((locale as Record<string, unknown>).tv, "tv");

      assertPluralAwareParity(enTv, theirs, name);
    });

    test(`${name} keeps every interpolation placeholder`, () => {
      const theirs = flatten((locale as Record<string, unknown>).tv, "tv");

      for (const [key, english] of enTv) {
        if (isUnusedPluralLeaf(key, name)) continue;
        const wanted = [...english.matchAll(/\{\{(\w+)\}\}/g)].map((m) => m[1]);
        const got = theirs.get(key) ?? "";

        for (const placeholder of wanted) {
          // A translation that dropped {{duration}} renders "ongoing for" and
          // nothing else — grammatical, plausible, and completely useless.
          expect(got).toContain(`{{${placeholder}}}`);
        }
      }

      assertExtraLeafPlaceholders(enTv, theirs);
    });

    test(`${name} is actually translated, not copied from English`, () => {
      const theirs = flatten((locale as Record<string, unknown>).tv, "tv");
      const identical = [...enTv.entries()].filter(
        ([key, english]) => theirs.get(key) === english,
      );

      // Duration units are legitimately near-identical across these locales
      // ("2d 3h"), so only the prose is required to differ.
      const prose = identical.filter(([key]) => !key.startsWith("tv.duration"));

      expect(prose).toEqual([]);
    });
  }
});

/**
 * Locale parity for the WHOLE public bundle, not just `tv.*` (spec
 * 2026-09-25-02). The per-resource status words ("No data", "Outage", …) and
 * the "No data, last checked 13:41" line live at the top level of status.json,
 * and a key missing from fr/de/es/zh renders as the raw key on a customer-facing
 * page. Every status the server can put on a component is resolved through
 * statusStyle(), so its label key is checked in every locale explicitly.
 */
const PUBLIC_STATUSES = [
  "up",
  "operational",
  "warning",
  "degraded",
  "down",
  "error",
  "abandoned",
  "maintenance",
  "stale",
  "created",
  "unknown",
];

const enAll = flatten(en);

describe("status page locale parity", () => {
  test("English defines the label of every public status, stale included", () => {
    for (const status of PUBLIC_STATUSES) {
      expect(enAll.has(statusStyle(status).labelKey)).toBe(true);
    }

    expect(statusStyle("stale").labelKey).toBe("noData");
    expect(enAll.has("noDataLastChecked")).toBe(true);
    expect(enAll.has("measuredCoverage")).toBe(true);
    expect(enAll.has("statusUnknown")).toBe(true);
  });

  for (const [name, locale] of Object.entries(LOCALES)) {
    test(`${name} defines every key English does, across the whole bundle`, () => {
      const theirs = flatten(locale);

      assertPluralAwareParity(enAll, theirs, name);
    });

    test(`${name} keeps every interpolation placeholder, across the whole bundle`, () => {
      const theirs = flatten(locale);

      for (const [key, english] of enAll) {
        if (isUnusedPluralLeaf(key, name)) continue;
        const wanted = [...english.matchAll(/\{\{(\w+)\}\}/g)].map((m) => m[1]);
        const got = theirs.get(key) ?? "";

        for (const placeholder of wanted) {
          expect(got).toContain(`{{${placeholder}}}`);
        }
      }

      assertExtraLeafPlaceholders(enAll, theirs);
    });

    test(`${name} translates the stale-status copy`, () => {
      const theirs = flatten(locale);

      for (const key of ["noData", "noDataLastChecked", "measuredCoverage"]) {
        expect(theirs.get(key)).toBeTruthy();
        expect(theirs.get(key)).not.toBe(enAll.get(key));
      }
    });
  }
});
