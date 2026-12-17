#!/usr/bin/env bun
/**
 * Verify the committed docs translations:
 *
 *   bun scripts/i18n/check-translations.ts [--locale fr]
 *   bun scripts/i18n/check-translations.ts --list-stale [--locale fr]
 *
 * Blocking errors (exit 1):
 *   - a translation file is missing from / not registered in the manifest,
 *   - a translation file changed after its manifest entry was recorded,
 *   - a manifest entry refers to a file that does not exist,
 *   - an up-to-date translated page dropped/changed a link target, modified a
 *     fenced code block or changed its headings compared to its English source.
 *     A stale page is not compared: its English source moved on (a Renovate
 *     tag bump in a code block, a reworded link), so it would always differ,
 *     and the stale warning already covers it. The comparison comes back once
 *     the page is re-translated.
 *
 * Warnings (non-blocking today):
 *   - the English source changed after the page was translated (stale),
 *   - an authored page has no translation yet (English fallback is served).
 *
 * `--list-stale` prints just those paths (missing + stale), one per line, for
 * selecting the next translation batch.
 */
import { checkManifest, compareHeadings, compareTranslation } from "../../src/lib/translations";
import {
  discoverTranslationLocales,
  parseCliArgs,
  readManifest,
  readSourceContent,
  readTranslatableSources,
  readTranslationContent,
  readTranslations,
} from "./io";

async function main(): Promise<void> {
  const args = parseCliArgs(process.argv.slice(2));
  if (args.help) {
    console.log("usage: bun scripts/i18n/check-translations.ts [--locale <code>] [--list-stale]");
    return;
  }

  const locales = args.locale ? [args.locale] : await discoverTranslationLocales();
  if (locales.length === 0) {
    console.log("[check-translations] no translation locales found — nothing to check");
    return;
  }

  const sources = await readTranslatableSources();
  let errorCount = 0;

  for (const locale of locales) {
    const translations = await readTranslations(locale);
    const manifest = await readManifest(locale);
    const result = checkManifest({ locale, sources, translations, manifest });

    if (args.listStale) {
      for (const path of [...result.missing, ...result.stale].sort()) {
        console.log(`${locale}\t${path}`);
      }
      continue;
    }

    const errors = [...result.errors];
    // Static safety checks per up-to-date translated page (links, fenced code
    // blocks, headings). Stale pages are skipped: see the header comment.
    const translationPaths = new Set(translations.map((file) => file.path));
    const stalePaths = new Set(result.stale);
    for (const source of sources) {
      if (!translationPaths.has(source.path) || stalePaths.has(source.path)) continue;
      const [sourceContent, translationContent] = await Promise.all([
        readSourceContent(source.path),
        readTranslationContent(locale, source.path),
      ]);
      const comparison = compareTranslation(sourceContent, translationContent, locale);
      for (const message of [
        ...comparison.linkErrors,
        ...comparison.fenceErrors,
        ...compareHeadings(sourceContent, translationContent),
      ]) {
        errors.push(`${source.path}: ${message}`);
      }
    }

    const staleWarnings = result.warnings.filter((w) => w.startsWith("stale translation"));
    if (result.missing.length > 0) {
      console.log(
        `[check-translations] ${locale}: ${result.missing.length} authored page(s) untranslated ` +
          `(list with --list-stale)`,
      );
    }
    for (const warning of staleWarnings) console.warn(`[check-translations] ${locale}: warning: ${warning}`);

    for (const error of errors) console.error(`[check-translations] ${locale}: error: ${error}`);
    errorCount += errors.length;

    if (errors.length === 0) {
      console.log(
        `[check-translations] ${locale}: ok (${translations.length} translated, ` +
          `${result.missing.length} untranslated, ${result.stale.length} stale)`,
      );
    }
  }

  if (errorCount > 0) process.exit(1);
}

main().catch((err) => {
  console.error("[check-translations]", err);
  process.exit(1);
});
