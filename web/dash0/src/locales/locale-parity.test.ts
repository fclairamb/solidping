import { describe, expect, it } from "vitest";
import fs from "node:fs";
import path from "node:path";

// Generalizes lib/operator-notifications-locales.test.ts (which covered one
// namespace) to the whole locales/ tree (spec
// 2026-09-07-02-untranslated-strings-and-demo-refusal-message §C). The bug
// class this guards against is a component that ships with `t()` calls whose
// keys only exist in `en` — it renders fine in English and silently falls
// back to raw English strings (or the raw dotted key, with no fallback) in
// every other locale. Comparing KEY SETS across locales — not values — is
// what catches "this namespace file was never updated for fr/de/es/zh" without
// having to know what any individual page renders.
//
// This test is expected to fail the day a new namespace or key is added to
// `en` but not mirrored elsewhere — that failure IS the point: fix the
// locale file, don't narrow this test.

const LOCALES_DIR = path.resolve(__dirname);
const LANGS = ["en", "fr", "de", "es", "zh", "ru", "pl", "ja", "ko", "it", "uk", "pt-BR", "pt-PT"] as const;

// Plural leaves are compared by BASE key, not literally: ru and pl need four
// categories (one/few/many/other) where en ships two (_one/_other), while zh,
// ja and ko carry only _other (Intl.PluralRules has just "other" for them). A
// base is a key ending in a CLDR plural suffix.
const PLURAL_SUFFIXES = ["_zero", "_one", "_two", "_few", "_many", "_other"] as const;

function splitPluralSuffix(key: string): [string, string] | null {
  for (const suffix of PLURAL_SUFFIXES) {
    if (key.endsWith(suffix)) return [key.slice(0, -suffix.length), suffix.slice(1)];
  }
  return null;
}

/** Leaves with their values, for placeholder checks. */
function flattenLeaves(obj: unknown, prefix = ""): Map<string, string> {
  const out = new Map<string, string>();
  if (obj === null || typeof obj !== "object" || Array.isArray(obj)) {
    if (prefix && typeof obj === "string") out.set(prefix, obj);
    return out;
  }
  for (const [key, value] of Object.entries(obj as Record<string, unknown>)) {
    const nextPrefix = prefix ? `${prefix}.${key}` : key;
    if (value !== null && typeof value === "object" && !Array.isArray(value)) {
      for (const [k, v] of flattenLeaves(value, nextPrefix)) out.set(k, v);
    } else {
      out.set(nextPrefix, String(value));
    }
  }
  return out;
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

/** Pure helper: which `base_category` leaves a language is missing for the
 * plural bases en defines, given the categories that language needs. */
function missingPluralLeaves(
  enKeys: string[],
  langKeys: Set<string>,
  categories: Iterable<string>,
): string[] {
  const bases = new Set(
    enKeys.flatMap((k) => splitPluralSuffix(k)?.[0] ?? []),
  );
  const missing: string[] = [];
  for (const base of bases) {
    for (const cat of categories) {
      if (!langKeys.has(`${base}_${cat}`)) missing.push(`${base}_${cat}`);
    }
  }
  return missing.sort();
}

function readJson(filePath: string): unknown {
  return JSON.parse(fs.readFileSync(filePath, "utf-8"));
}

const namespaces = fs
  .readdirSync(path.join(LOCALES_DIR, "en"))
  .filter((f) => f.endsWith(".json"))
  .map((f) => f.replace(/\.json$/, ""))
  .sort();

describe("locale parity — every namespace carries the same key set in every locale", () => {
  it("found at least one namespace to check (sanity check on the test itself)", () => {
    expect(namespaces.length).toBeGreaterThan(0);
  });

  it("plural parity helper is not a no-op (positive control)", () => {
    // ru and pl need one/few/many/other: a catalog missing _few must be caught.
    // ja and ko need other only: an extra _one must be caught.
    expect(
      missingPluralLeaves(
        ["x_one", "x_other"],
        new Set(["x_one", "x_many", "x_other"]),
        ["one", "few", "many", "other"],
      ),
    ).toEqual(["x_few"]);
    expect(
      missingPluralLeaves(["x_one", "x_other"], new Set(["x_one", "x_other"]), ["one", "other"]),
    ).toEqual([]);
  });

  for (const ns of namespaces) {
    const enPath = path.join(LOCALES_DIR, "en", `${ns}.json`);
    const enLeaves = flattenLeaves(readJson(enPath));

    // en's plural bases, with each base's suffix → value leaves.
    const enPlural = new Map<string, Map<string, string>>();
    const enPlain = new Map<string, string>();
    for (const [key, value] of enLeaves) {
      const split = splitPluralSuffix(key);
      if (split) {
        const [base, suffix] = split;
        if (!enPlural.has(base)) enPlural.set(base, new Map());
        enPlural.get(base)!.set(suffix, value);
      } else {
        enPlain.set(key, value);
      }
    }

    it.each(LANGS.filter((lang) => lang !== "en"))(
      `${ns}.json: %s matches en (key parity and plural categories)`,
      (lang) => {
        const bundlePath = path.join(LOCALES_DIR, lang, `${ns}.json`);
        expect(
          fs.existsSync(bundlePath),
          `${lang}/${ns}.json does not exist`,
        ).toBe(true);

        const leaves = flattenLeaves(readJson(bundlePath));
        const langPlural = new Map<string, Map<string, string>>();
        const langPlain = new Set<string>();
        for (const key of leaves.keys()) {
          const split = splitPluralSuffix(key);
          if (split) {
            const [base, suffix] = split;
            if (!langPlural.has(base)) langPlural.set(base, new Map());
            langPlural.get(base)!.set(suffix, leaves.get(key)!);
          } else {
            langPlain.add(key);
          }
        }

        // Non-plural keys must exist exactly, both ways.
        const missingPlain = [...enPlain.keys()].filter((k) => !langPlain.has(k)).sort();
        const extraPlain = [...langPlain].filter((k) => !enPlain.has(k)).sort();
        expect(
          missingPlain,
          `${lang}/${ns}.json is missing keys present in en: ${missingPlain.join(", ")}`,
        ).toEqual([]);
        expect(
          extraPlain,
          `${lang}/${ns}.json has keys not present in en (stale or renamed): ${extraPlain.join(", ")}`,
        ).toEqual([]);

        // Every en plural base must exist, and no base may be invented.
        const missingBases = [...enPlural.keys()].filter((b) => !langPlural.has(b)).sort();
        const extraBases = [...langPlural.keys()].filter((b) => !enPlural.has(b)).sort();
        expect(
          missingBases,
          `${lang}/${ns}.json is missing plural bases en defines: ${missingBases.join(", ")}`,
        ).toEqual([]);
        expect(
          extraBases,
          `${lang}/${ns}.json has plural bases en does not define: ${extraBases.join(", ")}`,
        ).toEqual([]);

        // Each language must provide every plural category its own CLDR rules
        // produce for realistic counts (ru/pl: one/few/many/other, ja/ko: other only). A two-category
        // language may express the singular with the plain key (en's `x` +
        // `x_other` shape), which i18next falls back to for count 1.
        const requiredCategories = pluralCategories(lang);
        for (const [base, langLeavesByCat] of langPlural) {
          for (const cat of requiredCategories) {
            const satisfied =
              langLeavesByCat.has(cat) ||
              (cat === "one" && requiredCategories.size === 2 && langPlain.has(base));
            expect(
              satisfied,
              `${lang}/${ns}.json is missing the ${cat} form of ${base} (needed by Intl.PluralRules("${lang}"))`,
            ).toBe(true);
          }
        }

        // No plural leaf in a category the language never selects (zh has
        // only `other`): i18next never reads it, and the Crowdin export drops
        // it, so it would come back as a removal in every download PR.
        const usedCategories = new Set(new Intl.PluralRules(lang).resolvedOptions().pluralCategories);
        const unusedLeaves = [...leaves.keys()]
          .filter((k) => {
            const split = splitPluralSuffix(k);
            return split && !usedCategories.has(split[1]);
          })
          .sort();
        expect(
          unusedLeaves,
          `${lang}/${ns}.json has plural forms Intl.PluralRules("${lang}") never uses (remove them, or run node scripts/i18n-normalize.mjs): ${unusedLeaves.join(", ")}`,
        ).toEqual([]);

        // Placeholder parity on plural leaves: a leaf that exists in en keeps
        // that leaf's exact {{placeholders}}; an extra category (_few/_many,
        // or _one on a plain+_other base) keeps the placeholders of its base's
        // en _other leaf (the reference i18next resolves it from).
        const tokenSet = (value: string) =>
          [...new Set([...value.matchAll(/\{\{(\w+)\}\}/g)].map((m) => m[1]))].sort();
        for (const [key, value] of leaves) {
          const split = splitPluralSuffix(key);
          if (!split) continue;
          const enBase = enPlural.get(split[0]);
          if (!enBase) continue;
          const reference =
            enLeaves.get(key) ?? enBase.get("other") ?? enBase.get("one") ?? enPlain.get(split[0]) ?? "";
          expect(
            tokenSet(value),
            `${lang}/${ns}.json ${key} does not keep the placeholders of its en reference`,
          ).toEqual(tokenSet(reference));
        }
      },
    );
  }
});

// The organization layout (routes/orgs/$org/organization.tsx) renders these
// nav.json keys as sibling tabs. Two tabs sharing a label in some locale is a
// real bug (spec 2026-09-25-09): the user cannot tell them apart without
// clicking, e.g. `nav:parameters` and `nav:settings` both read "Paramètres"
// in French before that spec renamed the former to "Variables". This is not
// generic key-set parity (covered above) — it catches a label COLLISION,
// which can appear in one locale and not others because translations aren't
// literal, so it has to be checked per locale rather than once against en.
const ORG_TAB_KEYS = [
  "members",
  "invitations",
  "requests",
  "usage",
  "privateLocations",
  "discovery",
  "reportSchedules",
  "parameters",
  "audit",
  "settings",
] as const;

describe("organization layout tabs — labels are pairwise distinct in every locale", () => {
  it.each(LANGS)("nav.json: %s has no duplicate tab label", (lang) => {
    const nav = readJson(path.join(LOCALES_DIR, lang, "nav.json")) as Record<string, unknown>;
    const labels = ORG_TAB_KEYS.map((key) => nav[key]);

    const seen = new Map<unknown, string[]>();
    for (const [key, label] of ORG_TAB_KEYS.map((k, i) => [k, labels[i]] as const)) {
      seen.set(label, [...(seen.get(label) ?? []), key]);
    }
    const collisions = [...seen.entries()].filter(([, keys]) => keys.length > 1);

    expect(
      collisions,
      `nav.json (${lang}) has tabs sharing a label: ${collisions
        .map(([label, keys]) => `"${String(label)}" used by ${keys.join(", ")}`)
        .join("; ")}`,
    ).toEqual([]);
  });
});
