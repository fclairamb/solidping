#!/usr/bin/env bun
/**
 * Recompute the translation manifest(s) after translation files are added or
 * reviewed. Run this whenever a batch of translated pages lands.
 *
 *   bun scripts/i18n/update-manifest.ts [--locale fr]
 *
 * The manifest records, per translated docs-relative path, the hash of the
 * English source it was translated from and the hash of the translation file.
 * `check-translations.ts` fails if a translation file changes without the
 * manifest being updated, and warns when the English source moved on.
 */
import { mkdir, writeFile } from "node:fs/promises";

import { MANIFEST_GENERATOR, type ManifestEntry, type TranslationManifest } from "../../src/lib/translations";
import {
  discoverTranslationLocales,
  manifestsDir,
  manifestFile,
  parseCliArgs,
  readTranslatableSources,
  readTranslations,
} from "./io";

async function main(): Promise<void> {
  const args = parseCliArgs(process.argv.slice(2));
  if (args.help) {
    console.log("usage: bun scripts/i18n/update-manifest.ts [--locale <code>]");
    return;
  }

  const locales = args.locale ? [args.locale] : await discoverTranslationLocales();
  if (locales.length === 0) {
    console.log("[update-manifest] no translation locales found under i18n/ — nothing to do");
    return;
  }

  const sources = await readTranslatableSources();
  const sourceHashes = new Map(sources.map((file) => [file.path, file.hash]));

  await mkdir(manifestsDir, { recursive: true });

  for (const locale of locales) {
    const translations = await readTranslations(locale);
    const files: Record<string, ManifestEntry> = {};
    const orphans: string[] = [];

    for (const translation of translations) {
      const sourceHash = sourceHashes.get(translation.path);
      if (!sourceHash) {
        orphans.push(translation.path);
        continue;
      }
      files[translation.path] = { sourceHash, translatedHash: translation.hash };
    }

    if (orphans.length > 0) {
      console.error(
        `[update-manifest] ${locale}: ${orphans.length} translation file(s) have no translatable English source:\n` +
          orphans.map((p) => `  - ${p}`).join("\n") +
          "\nRemove them (excluded paths such as api/, internal/ or changelog.md must not be translated).",
      );
      process.exitCode = 1;
      continue;
    }

    // Stable key order so diffs stay readable.
    const sorted: Record<string, ManifestEntry> = {};
    for (const key of Object.keys(files).sort()) sorted[key] = files[key];

    const manifest: TranslationManifest = {
      generator: MANIFEST_GENERATOR,
      locale,
      files: sorted,
    };

    await writeFile(manifestFile(locale), `${JSON.stringify(manifest, null, 2)}\n`);
    console.log(`[update-manifest] ${locale}: ${Object.keys(sorted).length} file(s) -> ${manifestFile(locale)}`);
  }
}

main().catch((err) => {
  console.error("[update-manifest]", err);
  process.exit(1);
});
