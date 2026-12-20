#!/usr/bin/env bun
/**
 * Post-build check for translated docs: every translated page must have a
 * built page at its locale route, with the locale's <html lang> and the
 * translated page title in the document. Run after `bun run build:fr` (or a
 * full DOCS_LOCALES build):
 *
 *   bun scripts/i18n/verify-locale-build.ts [--locale fr]
 *
 * Catches the failure mode a green build does not: a translated Markdown file
 * silently dropped because its front matter or directory mapping is wrong, or
 * a page served from the English fallback instead of the translation.
 */
import { readFile } from "node:fs/promises";
import { join } from "node:path";

import {
  discoverTranslationLocales,
  parseCliArgs,
  readSourceContent,
  readTranslationContent,
  readTranslations,
  siteDir,
} from "./io";

const buildDir = join(siteDir, "build");

// Matches localeConfigs in docusaurus.config.ts.
const HTML_LANG: Record<string, string> = {
  en: "en",
  fr: "fr",
  de: "de",
  es: "es",
  "pt-BR": "pt-BR",
  "pt-PT": "pt-PT",
  zh: "zh-Hans",
};

function frontMatterValue(markdown: string, key: string): string | undefined {
  const fm = markdown.match(/^---\n([\s\S]*?)\n---/);
  if (!fm) return undefined;
  const match = fm[1].match(new RegExp(`^${key}:\\s*(.*)$`, "m"));
  if (!match) return undefined;
  return match[1].trim().replace(/^["']|["']$/g, "");
}

/** Docs-relative path -> locale route path (without locale prefix). */
function docRoute(relPath: string, sourceMarkdown: string): string {
  const slug = frontMatterValue(sourceMarkdown, "slug");
  if (slug) return slug.startsWith("/") ? slug : `/${slug}`;

  let route = `/${relPath.replace(/\.mdx?$/, "")}`;
  if (route.endsWith("/index")) route = route.slice(0, -"/index".length) || "/";
  return route;
}

function markdownInlineToText(value: string): string {
  return value
    .replace(/`([^`]*)`/g, "$1")
    .replace(/\*\*([^*]+)\*\*/g, "$1")
    .replace(/(^|\s)_([^_]+)_(?=\s|$)/g, "$1$2")
    .replace(/\[([^\]]+)\]\([^)]*\)/g, "$1");
}

/** First level-1 Markdown heading outside code fences, as plain text. */
function firstH1(markdown: string): string | undefined {
  let fence: string | undefined;
  for (const line of markdown.replace(/\r\n/g, "\n").split("\n")) {
    if (fence) {
      if (new RegExp(`^\\s*${fence[0]}{${fence.length},}\\s*$`).test(line)) fence = undefined;
      continue;
    }
    const fenceMatch = line.match(/^\s*(`{3,}|~{3,})/);
    if (fenceMatch) {
      fence = fenceMatch[1];
      continue;
    }
    const h1 = line.match(/^#\s+(.*?)\s*$/);
    if (h1) return markdownInlineToText(h1[1]).trim();
  }
  return undefined;
}

/**
 * Which locales this build must contain: the non-English entries of
 * DOCS_LOCALES when set (what the build was asked for), otherwise every locale
 * that has translations in the repo.
 */
function targetLocales(): string[] {
  const fromEnv = (process.env.DOCS_LOCALES ?? "")
    .split(",")
    .map((locale) => locale.trim())
    .filter((locale) => locale !== "" && locale !== "en");
  return fromEnv.length > 0 ? [...new Set(fromEnv)] : [];
}

function decodeEntities(html: string): string {
  return html
    .replace(/&#x27;|&#39;|&apos;/g, "'")
    .replace(/&quot;/g, '"')
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&nbsp;/g, " ")
    .replace(/&amp;/g, "&");
}

async function main(): Promise<void> {
  const args = parseCliArgs(process.argv.slice(2));
  if (args.help) {
    console.log("usage: bun scripts/i18n/verify-locale-build.ts [--locale <code>]");
    return;
  }

  const locales = args.locale ? [args.locale] : targetLocales();
  const buildLocales = locales.length > 0 ? locales : await discoverTranslationLocales();
  if (buildLocales.length === 0) {
    console.log("[verify-locale-build] no translated locales found — nothing to verify");
    return;
  }

  let errors = 0;
  for (const locale of buildLocales) {
    const translations = await readTranslations(locale);
    if (translations.length === 0) {
      console.log(`[verify-locale-build] ${locale}: no translated pages yet — skipping`);
      continue;
    }

    const expectedLang = HTML_LANG[locale];
    if (!expectedLang) {
      console.error(`[verify-locale-build] ${locale}: no html lang mapping in this script`);
      errors += 1;
      continue;
    }

    let checked = 0;
    for (const translation of translations) {
      const source = await readSourceContent(translation.path);
      const translated = await readTranslationContent(locale, translation.path);
      const route = docRoute(translation.path, source);
      const htmlPath = join(buildDir, locale, `${route}.html`);

      let html: string;
      try {
        html = await readFile(htmlPath, "utf8");
      } catch {
        console.error(
          `[verify-locale-build] ${locale}: ${translation.path}: built page missing at build/${locale}${route}.html`,
        );
        errors += 1;
        continue;
      }

      if (!html.includes(`<html lang="${expectedLang}"`)) {
        console.error(
          `[verify-locale-build] ${locale}: ${translation.path}: page lacks <html lang="${expectedLang}">`,
        );
        errors += 1;
      }

      const title = frontMatterValue(translated, "title");
      const decodedHtml = decodeEntities(html);
      if (title && !decodedHtml.includes(title)) {
        console.error(
          `[verify-locale-build] ${locale}: ${translation.path}: translated title "${title}" ` +
            `not found in build/${locale}${route}.html (English fallback served?)`,
        );
        errors += 1;
      }

      // When the front-matter title is identical in both languages (25 pages:
      // Docker, Go, Incidents, ...), the title check above proves nothing.
      // The Markdown H1 usually is translated, so assert that too when present.
      const sourceH1 = firstH1(source);
      const translatedH1 = firstH1(translated);
      if (translatedH1 && translatedH1 !== sourceH1 && !decodedHtml.includes(translatedH1)) {
        console.error(
          `[verify-locale-build] ${locale}: ${translation.path}: translated heading "${translatedH1}" ` +
            `not found in build/${locale}${route}.html (English fallback served?)`,
        );
        errors += 1;
      }
      checked += 1;
    }

    console.log(`[verify-locale-build] ${locale}: verified ${checked}/${translations.length} page(s)`);
  }

  if (errors > 0) process.exit(1);
}

main().catch((err) => {
  console.error("[verify-locale-build]", err);
  process.exit(1);
});
