#!/usr/bin/env bun
/**
 * Give every translated heading an explicit anchor matching the English page's
 * heading id:
 *
 *   bun scripts/i18n/apply-source-anchors.ts --locale fr
 *
 * Docusaurus derives a heading's id from its text. Once the heading is
 * translated, that id changes, and every link to it (same-page `#anchor` and
 * cross-page `/page#anchor`) breaks. Pinning `{#english-id}` on translated
 * headings keeps anchors identical across locales, so links written in any
 * language work in every locale build.
 *
 * The English heading ids are read from the *built* English HTML (ground truth,
 * including Docusaurus's de-duplication and explicit `{#...}` anchors), so run
 * an English build (`bun run build`) before this. Run
 * `update:i18n-manifest` afterwards because translation files change.
 */
import { readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";

import {
  discoverTranslationLocales,
  parseCliArgs,
  readSourceContent,
  readTranslationContent,
  readTranslations,
  siteDir,
  translationContentDir,
} from "./io";

const buildDir = join(siteDir, "build");

function frontMatterValue(markdown: string, key: string): string | undefined {
  const fm = markdown.match(/^---\n([\s\S]*?)\n---/);
  if (!fm) return undefined;
  const match = fm[1].match(new RegExp(`^${key}:\\s*(.*)$`, "m"));
  if (!match) return undefined;
  return match[1].trim().replace(/^["']|["']$/g, "");
}

function docRoute(relPath: string, sourceMarkdown: string): string {
  const slug = frontMatterValue(sourceMarkdown, "slug");
  if (slug) return slug.startsWith("/") ? slug : `/${slug}`;
  let route = `/${relPath.replace(/\.mdx?$/, "")}`;
  if (route.endsWith("/index")) route = route.slice(0, -"/index".length) || "/";
  return route;
}

/** English heading ids (h2-h6) in document order from a built page. */
async function englishHeadingIds(route: string): Promise<string[] | undefined> {
  let html: string;
  try {
    html = await readFile(join(buildDir, `${route}.html`), "utf8");
  } catch {
    return undefined;
  }
  const ids: string[] = [];
  for (const match of html.matchAll(/<h([2-6])[^>]*\bid="([^"]+)"/g)) ids.push(match[2]);
  return ids;
}

/** Rewrites the translated markdown, pinning each h2-h6 heading to its source id. */
function pinAnchors(markdown: string, ids: string[]): { markdown: string; headings: number; changed: number } {
  const lines = markdown.replace(/\r\n/g, "\n").split("\n");
  const headingLines: number[] = [];
  let fence: string | undefined;
  for (let i = 0; i < lines.length; i += 1) {
    const line = lines[i];
    if (fence) {
      if (new RegExp(`^\\s*${fence[0]}{${fence.length},}\\s*$`).test(line)) fence = undefined;
      continue;
    }
    const fenceMatch = line.match(/^\s*(`{3,}|~{3,})/);
    if (fenceMatch) {
      fence = fenceMatch[1];
      continue;
    }
    if (/^#{2,6}\s+/.test(line)) headingLines.push(i);
  }

  if (headingLines.length !== ids.length) {
    return { markdown, headings: headingLines.length, changed: -1 };
  }

  let changed = 0;
  headingLines.forEach((lineIndex, index) => {
    const line = lines[lineIndex];
    const withoutAnchor = line.replace(/\s*\{#[^}]+\}\s*$/, "").trimEnd();
    const next = `${withoutAnchor} {#${ids[index]}}`;
    if (next !== line) {
      lines[lineIndex] = next;
      changed += 1;
    }
  });

  return { markdown: lines.join("\n"), headings: headingLines.length, changed };
}

async function main(): Promise<void> {
  const args = parseCliArgs(process.argv.slice(2));
  if (args.help || !args.locale) {
    console.log("usage: bun scripts/i18n/apply-source-anchors.ts --locale <code>");
    process.exit(args.help ? 0 : 1);
  }
  const locale = args.locale;

  let processed = 0;
  let mismatched = 0;
  let totalChanged = 0;
  for (const translation of await readTranslations(locale)) {
    const source = await readSourceContent(translation.path);
    const route = docRoute(translation.path, source);
    const ids = await englishHeadingIds(route);
    if (!ids) {
      console.error(`[apply-source-anchors] ${locale}: ${translation.path}: no built English page at build${route}.html (run an English build first)`);
      mismatched += 1;
      continue;
    }
    const current = await readTranslationContent(locale, translation.path);
    const result = pinAnchors(current, ids);
    if (result.changed < 0) {
      console.error(
        `[apply-source-anchors] ${locale}: ${translation.path}: ${result.headings} translated headings vs ${ids.length} English ids — skipped`,
      );
      mismatched += 1;
      continue;
    }
    if (result.markdown !== current) {
      await writeFile(join(translationContentDir(locale), translation.path), result.markdown);
    }
    totalChanged += result.changed;
    processed += 1;
  }

  console.log(
    `[apply-source-anchors] ${locale}: ${processed} page(s) checked, ${totalChanged} heading anchor(s) pinned, ${mismatched} mismatch(es)`,
  );
  if (mismatched > 0) process.exit(1);
}

main().catch((err) => {
  console.error("[apply-source-anchors]", err);
  process.exit(1);
});
