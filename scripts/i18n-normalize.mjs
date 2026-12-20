#!/usr/bin/env node
// Rewrites every translation catalog in the key order of its English source,
// so a diff of a translation file shows changed strings, not moved keys.
//
// Why: Crowdin (.github/workflows/crowdin.yml) exports keys in the order of
// the English file and puts i18next plural keys (x_one, x_few...) at the end
// of their object, while hand-edited files drift. Running this on both sides
// keeps a Crowdin pull request down to real translation changes.
//
// Rules, per object level:
// - keys follow en's order; a nested object is normalized against en's one;
// - plural leaves of one base (x_zero ... x_other) stay together where en's
//   first leaf of that base is, in CLDR order (a language may have more
//   categories than en: ru adds _few and _many);
// - keys en does not have keep their relative order, at the end;
// - in the i18next catalogs (dash0, status0), a plural leaf whose category the
//   language never uses is dropped (zh has only `other`, so x_one goes):
//   i18next never reads it, and Crowdin drops it on export anyway;
// - 2-space indent, trailing newline.
//
// Usage: node scripts/i18n-normalize.mjs          rewrite the files
//        node scripts/i18n-normalize.mjs --check  list unnormalized files, exit 1 if any

import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");

export const CATALOG_DIRS = [
  "web/dash0/src/locales",
  "web/status0/src/locales",
  "server/internal/i18n/locales",
];

/** Catalogs read by i18next, which picks plural leaves with Intl.PluralRules.
 * The server's Go catalogs pair _one/_other themselves: leave them alone. */
const I18NEXT_DIRS = new Set(["web/dash0/src/locales", "web/status0/src/locales"]);

/** Every plural category `lang` can ever select (zh: other; ru: one, few, many, other). */
export function pluralCategories(lang) {
  return new Set(new Intl.PluralRules(lang).resolvedOptions().pluralCategories);
}

const PLURAL_ORDER = ["zero", "one", "two", "few", "many", "other"];
const PLURAL_RE = /^(.+)_(zero|one|two|few|many|other)$/;

const isObject = (v) => v !== null && typeof v === "object" && !Array.isArray(v);

/** Returns `obj` with its keys in `en`'s order (see the rules above). When
 * `categories` is given, plural leaves of any other category are dropped. */
export function normalize(obj, en, categories) {
  if (!isObject(obj)) return obj;
  const enObj = isObject(en) ? en : {};
  const out = {};
  const emit = (key) => {
    if (key in out || !(key in obj)) return;
    const m = PLURAL_RE.exec(key);
    if (categories && m && !isObject(obj[key]) && !categories.has(m[2])) return;
    out[key] = normalize(obj[key], enObj[key], categories);
  };
  const pluralGroup = (base) =>
    Object.keys(obj)
      .map((k) => [k, PLURAL_RE.exec(k)])
      .filter(([, m]) => m && m[1] === base)
      .sort(([, a], [, b]) => PLURAL_ORDER.indexOf(a[2]) - PLURAL_ORDER.indexOf(b[2]))
      .map(([k]) => k);

  for (const key of Object.keys(enObj)) {
    const m = PLURAL_RE.exec(key);
    if (m) {
      for (const k of pluralGroup(m[1])) emit(k);
    } else {
      emit(key);
    }
  }
  for (const key of Object.keys(obj)) emit(key);
  return out;
}

export function format(obj) {
  return `${JSON.stringify(obj, null, 2)}\n`;
}

/** Every [translation file, its en source, plural categories or null] under the catalog dirs. */
export function catalogFiles(root = ROOT) {
  const pairs = [];
  for (const dir of CATALOG_DIRS) {
    const base = path.join(root, dir);
    const enDir = path.join(base, "en");
    if (!fs.existsSync(enDir)) continue;
    for (const lang of fs.readdirSync(base)) {
      const langDir = path.join(base, lang);
      if (lang === "en" || !fs.statSync(langDir).isDirectory()) continue;
      for (const file of fs.readdirSync(langDir)) {
        const enFile = path.join(enDir, file);
        if (file.endsWith(".json") && fs.existsSync(enFile)) {
          pairs.push([
            path.join(langDir, file),
            enFile,
            I18NEXT_DIRS.has(dir) ? pluralCategories(lang) : null,
          ]);
        }
      }
    }
  }
  return pairs;
}

/** Normalized content of `file`, or null when it already is. */
export function normalizedContent(file, enFile, categories) {
  const current = fs.readFileSync(file, "utf-8");
  const wanted = format(
    normalize(JSON.parse(current), JSON.parse(fs.readFileSync(enFile, "utf-8")), categories),
  );
  return current === wanted ? null : wanted;
}

function main() {
  const check = process.argv.includes("--check");
  const changed = [];
  for (const [file, enFile, categories] of catalogFiles()) {
    const wanted = normalizedContent(file, enFile, categories);
    if (wanted === null) continue;
    changed.push(path.relative(ROOT, file));
    if (!check) fs.writeFileSync(file, wanted);
  }
  if (check && changed.length > 0) {
    console.error(
      `${changed.length} translation file(s) not normalized (key order, or a plural form the language never uses); run node scripts/i18n-normalize.mjs:\n  ${changed.join("\n  ")}`,
    );
    process.exit(1);
  }
  if (!check) console.log(`${changed.length} translation file(s) rewritten`);
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main();
}
