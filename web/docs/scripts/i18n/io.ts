/**
 * Filesystem helpers shared by the translation scripts (scripts/i18n/*).
 * Everything path-specific stays here so the CLI wrappers stay thin.
 */
import { readdir, readFile } from "node:fs/promises";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";

import {
  isTranslatableDocPath,
  sourceHash,
  translationFilePath,
  type HashedFile,
  type TranslationManifest,
} from "../../src/lib/translations";

export const siteDir = join(dirname(fileURLToPath(import.meta.url)), "..", "..");
export const docsDir = join(siteDir, "docs");
export const i18nDir = join(siteDir, "i18n");
export const manifestsDir = join(siteDir, "i18n-manifests");

/** Locale files live under the docs plugin's content dir (mirrors docs/). */
export function translationContentDir(locale: string): string {
  return join(siteDir, translationFilePath(locale, ""));
}

/** Recursively lists files under root as POSIX-style relative paths, sorted. */
export async function walkFiles(root: string, subdir = ""): Promise<string[]> {
  const dir = join(root, subdir);
  let entries;
  try {
    entries = await readdir(dir, { withFileTypes: true });
  } catch (err) {
    if ((err as NodeJS.ErrnoException).code === "ENOENT") return [];
    throw err;
  }

  const files: string[] = [];
  for (const entry of entries.sort((a, b) => a.name.localeCompare(b.name))) {
    const rel = subdir === "" ? entry.name : `${subdir}/${entry.name}`;
    if (entry.isDirectory()) {
      files.push(...(await walkFiles(root, rel)));
    } else if (entry.isFile()) {
      files.push(rel);
    }
  }
  return files;
}

/** Every authored, translatable source doc with its content hash. */
export async function readTranslatableSources(): Promise<HashedFile[]> {
  const files = await walkFiles(docsDir);
  const result: HashedFile[] = [];
  for (const path of files.filter(isTranslatableDocPath)) {
    const content = await readFile(join(docsDir, path), "utf8");
    result.push({ path, hash: sourceHash(content) });
  }
  return result;
}

/** Every Markdown translation file present for a locale. */
export async function readTranslations(locale: string): Promise<HashedFile[]> {
  const dir = translationContentDir(locale);
  const files = await walkFiles(dir);
  const result: HashedFile[] = [];
  for (const path of files.filter((p) => /\.mdx?$/.test(p))) {
    const content = await readFile(join(dir, path), "utf8");
    result.push({ path, hash: sourceHash(content) });
  }
  return result;
}

export async function readTranslationContent(locale: string, relPath: string): Promise<string> {
  return readFile(join(translationContentDir(locale), relPath), "utf8");
}

export async function readSourceContent(relPath: string): Promise<string> {
  return readFile(join(docsDir, relPath), "utf8");
}

export async function readManifest(locale: string): Promise<TranslationManifest | undefined> {
  const path = join(manifestsDir, `${locale}.json`);
  try {
    return JSON.parse(await readFile(path, "utf8")) as TranslationManifest;
  } catch (err) {
    if ((err as NodeJS.ErrnoException).code === "ENOENT") return undefined;
    throw err;
  }
}

export function manifestFile(locale: string): string {
  return join(manifestsDir, `${locale}.json`);
}

/** Locales with translation content or a manifest (excluding the default). */
export async function discoverTranslationLocales(): Promise<string[]> {
  const locales = new Set<string>();

  for (const entry of await readdir(i18nDir, { withFileTypes: true }).catch(() => [])) {
    if (entry.isDirectory() && entry.name !== "en") locales.add(entry.name);
  }
  for (const entry of await readdir(manifestsDir, { withFileTypes: true }).catch(() => [])) {
    if (entry.isFile() && entry.name.endsWith(".json")) locales.add(entry.name.replace(/\.json$/, ""));
  }

  return [...locales].sort();
}

export function relativeToSite(absPath: string): string {
  return relative(siteDir, absPath);
}

/** Locale codes are path segments: keep them to `xx` or `xx-YY` only. */
const LOCALE_PATTERN = /^[a-z]{2}(-[A-Z]{2})?$/;

/** Minimal CLI flag parser for --locale x, --list-stale, --help. */
export function parseCliArgs(argv: string[]): {
  locale?: string;
  listStale: boolean;
  help: boolean;
} {
  const result: { locale?: string; listStale: boolean; help: boolean } = {
    listStale: false,
    help: false,
  };
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === "--locale" || arg === "-l") {
      result.locale = argv[i + 1];
      i += 1;
    } else if (arg.startsWith("--locale=")) {
      result.locale = arg.slice("--locale=".length);
    } else if (arg === "--list-stale") {
      result.listStale = true;
    } else if (arg === "--help" || arg === "-h") {
      result.help = true;
    } else {
      throw new Error(`unknown argument: ${arg}`);
    }
  }
  if (result.locale !== undefined && !LOCALE_PATTERN.test(result.locale)) {
    throw new Error(`invalid locale "${result.locale}" (expected xx or xx-YY)`);
  }
  return result;
}
