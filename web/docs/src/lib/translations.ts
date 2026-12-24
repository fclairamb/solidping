/**
 * Pure helpers behind the docs translation pipeline (scripts/i18n/*).
 *
 * Kept in src/lib so `bun test ./src` exercises them independently of the
 * filesystem wrappers, the same split as changelog.ts and apiMarkdown.ts.
 */
import { createHash } from "node:crypto";

export const DEFAULT_LOCALE = "en";

export const MANIFEST_GENERATOR = "solidping-docs-i18n/1";

/**
 * Paths under docs/ that are never translated:
 *   - api/       generated from the OpenAPI spec on every build
 *   - internal/  internal engineering notes, not user documentation
 *   - changelog.md  generated from the root CHANGELOG.md on every build
 */
export function isTranslatableDocPath(relPath: string): boolean {
  const path = relPath.replace(/^\/+/, "");
  if (!/\.mdx?$/.test(path)) return false;
  if (path === "changelog.md") return false;
  if (path.startsWith("api/")) return false;
  if (path.startsWith("internal/")) return false;
  return true;
}

/** The SolidPing image tag, as matched by the custom manager of .github/renovate.json. */
const SOLIDPING_IMAGE_TAG = /(ghcr\.io\/fclairamb\/solidping:)\d+\.\d+(?:\.\d+)?\b/g;

/**
 * Renovate bumps this tag in the English and translated pages at each release
 * and cannot update the manifest: a new tag is not a content change.
 */
function ignoreImageTag(content: string): string {
  return content.replace(SOLIDPING_IMAGE_TAG, "$1VERSION");
}

/**
 * CRLF is normalized so a Windows checkout does not invalidate every entry, and
 * the SolidPing image tag so that a version bump does not either.
 */
export function sourceHash(content: string): string {
  const normalized = ignoreImageTag(content.replace(/\r\n/g, "\n"));
  return `sha256:${createHash("sha256").update(normalized).digest("hex")}`;
}

/**
 * Where a translated copy of docs/<relPath> lives. Docusaurus reads translated
 * Markdown from the locale's plugin content directory, mirroring the source.
 */
export function translationFilePath(locale: string, relPath: string): string {
  return `i18n/${locale}/docusaurus-plugin-content-docs/current/${relPath}`;
}

export interface ManifestEntry {
  sourceHash: string;
  translatedHash: string;
}

export interface TranslationManifest {
  generator: string;
  locale: string;
  files: Record<string, ManifestEntry>;
}

export interface HashedFile {
  path: string;
  hash: string;
}

export interface ManifestCheckInput {
  locale: string;
  /** Every translatable source doc (docs-relative path + content hash). */
  sources: HashedFile[];
  /** Every existing translation file for the locale (docs-relative path + hash). */
  translations: HashedFile[];
  manifest: TranslationManifest | undefined;
}

export interface ManifestCheckResult {
  /** Manifest/file inconsistencies (blocking). */
  errors: string[];
  /** Stale or missing translations (warnings today). */
  warnings: string[];
  /** Sources with no translation file. */
  missing: string[];
  /** Translated files whose source content changed since translation. */
  stale: string[];
}

export function checkManifest(input: ManifestCheckInput): ManifestCheckResult {
  const { locale, sources, translations, manifest } = input;
  const errors: string[] = [];
  const warnings: string[] = [];
  const missing: string[] = [];
  const stale: string[] = [];

  const sourceByPath = new Map(sources.map((file) => [file.path, file.hash]));
  const translationByPath = new Map(translations.map((file) => [file.path, file.hash]));
  const manifestFiles = manifest?.files ?? {};

  if (manifest && manifest.locale !== locale) {
    errors.push(
      `manifest locale "${manifest.locale}" does not match the directory being checked ("${locale}")`,
    );
  }
  if (manifest && manifest.generator !== MANIFEST_GENERATOR) {
    errors.push(
      `manifest generator "${manifest.generator}" is not "${MANIFEST_GENERATOR}" (regenerate it)`,
    );
  }

  // Every translation file must be registered with a matching content hash.
  for (const [path, hash] of translationByPath) {
    if (!sourceByPath.has(path)) {
      errors.push(`translation "${path}" has no translatable source document`);
      continue;
    }
    const entry = manifestFiles[path];
    if (!entry) {
      errors.push(
        `translation "${path}" is not registered in the ${locale} manifest (run update:i18n-manifest)`,
      );
      continue;
    }
    if (entry.translatedHash !== hash) {
      errors.push(
        `translation "${path}" changed after its manifest entry was recorded ` +
          `(run update:i18n-manifest after reviewing it)`,
      );
    }
  }

  // Every manifest entry must point at an existing translation file.
  for (const path of Object.keys(manifestFiles)) {
    if (!translationByPath.has(path)) {
      errors.push(`manifest entry "${path}" has no translation file at ${translationFilePath(locale, path)}`);
      continue;
    }
    const sourceHashNow = sourceByPath.get(path);
    if (sourceHashNow !== undefined && manifestFiles[path].sourceHash !== sourceHashNow) {
      stale.push(path);
      warnings.push(`stale translation: the English source of "${path}" changed after translation`);
    }
  }

  // Authored pages still without a translation.
  for (const source of sources) {
    if (!translationByPath.has(source.path)) {
      missing.push(source.path);
      warnings.push(`untranslated page: "${source.path}"`);
    }
  }

  // Stable ordering for deterministic CLI output.
  for (const list of [errors, warnings, missing, stale]) list.sort();
  return { errors, warnings, missing, stale };
}

/**
 * Markdown/HTML link targets in a document, deduplicated and sorted. Used to
 * prove a translation kept every link target: the translated page must point
 * at exactly the same set of destinations as its English source.
 *
 * Authored docs write docs links without the /docs baseUrl prefix (for example
 * `/features/incidents`), because Docusaurus prepends the site baseUrl *and* the
 * locale prefix to site-root links at render time. Keeping targets identical
 * across languages is therefore all a translation has to do.
 */
export function extractLinkTargets(markdown: string): string[] {
  const targets = new Set<string>();

  // Inline links and images: [text](target "title") / ![alt](target)
  const inline = /!?\[[^\]]*\]\(\s*(<[^>]+>|[^)\s]+)(?:\s+["'(][^)]*)?\)/g;
  for (const match of markdown.matchAll(inline)) {
    targets.add(cleanTarget(match[1]));
  }

  // Raw HTML/JSX href attributes: <a href="/docs/foo">
  for (const match of markdown.matchAll(/\bhref=(["'])(.*?)\1/g)) {
    targets.add(cleanTarget(match[2]));
  }

  // Reference-style definitions: [id]: https://example.com
  for (const match of markdown.matchAll(/^[ \t]*\[[^\]]+\]:[ \t]*(\S+)/gm)) {
    targets.add(cleanTarget(match[1]));
  }

  return [...targets].sort();
}

function cleanTarget(raw: string): string {
  return raw.trim().replace(/^<|>$/g, "");
}

/**
 * Fenced code blocks (with their fence lines), in order. Translations must
 * keep these byte-identical: they are the executable/config examples.
 */
export function extractCodeFences(markdown: string): string[] {
  const fences: string[] = [];
  const lines = markdown.replace(/\r\n/g, "\n").split("\n");
  let open: { marker: string; buffer: string[] } | undefined;
  for (const line of lines) {
    if (open) {
      open.buffer.push(line);
      const close = new RegExp(`^\\s*${open.marker[0]}{${open.marker.length},}\\s*$`);
      if (close.test(line)) {
        fences.push(open.buffer.join("\n"));
        open = undefined;
      }
      continue;
    }
    const match = line.match(/^\s*(`{3,}|~{3,})/);
    if (match) open = { marker: match[1], buffer: [line] };
  }
  return fences;
}

export interface HeadingInfo {
  level: number;
  text: string;
  explicitAnchor?: string;
}

/** Markdown h2-h6 headings (outside code fences), in document order. */
export function extractHeadings(markdown: string): HeadingInfo[] {
  const headings: HeadingInfo[] = [];
  const lines = markdown.replace(/\r\n/g, "\n").split("\n");
  let fence: string | undefined;
  for (const line of lines) {
    if (fence) {
      if (new RegExp(`^\\s*${fence[0]}{${fence.length},}\\s*$`).test(line)) fence = undefined;
      continue;
    }
    const fenceMatch = line.match(/^\s*(`{3,}|~{3,})/);
    if (fenceMatch) {
      fence = fenceMatch[1];
      continue;
    }
    const heading = line.match(/^(#{2,6})\s+(.*?)\s*$/);
    if (!heading) continue;
    const anchor = heading[2].match(/^(.*?)\s*\{#([^}]+)\}\s*$/);
    headings.push({
      level: heading[1].length,
      text: anchor ? anchor[1] : heading[2],
      explicitAnchor: anchor ? anchor[2] : undefined,
    });
  }
  return headings;
}

/**
 * Structural + anchor parity between an English page and its translation:
 * same count and levels of h2-h6 headings, every translated heading carries an
 * explicit `{#id}` (pinned by apply-source-anchors.ts), and any anchor the
 * English heading declares explicitly is preserved verbatim.
 */
export function compareHeadings(source: string, translation: string): string[] {
  const errors: string[] = [];
  const sourceHeadings = extractHeadings(source);
  const translatedHeadings = extractHeadings(translation);

  if (sourceHeadings.length !== translatedHeadings.length) {
    return [
      `heading count differs from the English source (${translatedHeadings.length} vs ${sourceHeadings.length})`,
    ];
  }

  sourceHeadings.forEach((sourceHeading, index) => {
    const translated = translatedHeadings[index];
    if (sourceHeading.level !== translated.level) {
      errors.push(
        `heading #${index + 1} level differs from the English source (h${translated.level} vs h${sourceHeading.level})`,
      );
    }
    if (!translated.explicitAnchor) {
      errors.push(
        `heading #${index + 1} ("${translated.text}") has no explicit {#anchor} — run apply-source-anchors.ts`,
      );
    } else if (
      sourceHeading.explicitAnchor !== undefined &&
      translated.explicitAnchor !== sourceHeading.explicitAnchor
    ) {
      errors.push(
        `heading #${index + 1} anchor "{${translated.explicitAnchor}}" differs from the English anchor "{${sourceHeading.explicitAnchor}}"`,
      );
    }
  });

  return errors;
}

/**
 * Checks a single translated page against its English source:
 *   - link targets are identical (same-page `#anchors` excepted: Docusaurus
 *     derives them from the translated heading text, and `onBrokenAnchors`
 *     checks the result at build time),
 *   - fenced code blocks are byte-identical, the SolidPing image tag excepted.
 */
export function compareTranslation(
  source: string,
  translation: string,
  _locale: string,
): { linkErrors: string[]; fenceErrors: string[] } {
  const linkTarget = (target: string) => !target.startsWith("#");
  const expectedLinks = extractLinkTargets(source).filter(linkTarget);
  const actualLinks = extractLinkTargets(translation).filter(linkTarget);
  const missingLinks = expectedLinks.filter((l) => !actualLinks.includes(l));
  const extraLinks = actualLinks.filter((l) => !expectedLinks.includes(l));

  const linkErrors: string[] = [];
  if (missingLinks.length > 0) {
    linkErrors.push(`link target(s) missing from translation: ${missingLinks.join(", ")}`);
  }
  if (extraLinks.length > 0) {
    linkErrors.push(`unexpected link target(s) in translation: ${extraLinks.join(", ")}`);
  }

  const fenceErrors: string[] = [];
  const expectedFences = extractCodeFences(ignoreImageTag(source));
  const actualFences = extractCodeFences(ignoreImageTag(translation));
  const count = Math.max(expectedFences.length, actualFences.length);
  for (let i = 0; i < count; i += 1) {
    if (expectedFences[i] !== actualFences[i]) {
      fenceErrors.push(
        expectedFences[i] === undefined
          ? `extra fenced code block #${i + 1}`
          : actualFences[i] === undefined
            ? `missing fenced code block #${i + 1}`
            : `fenced code block #${i + 1} differs from the English source`,
      );
    }
  }

  return { linkErrors, fenceErrors };
}
