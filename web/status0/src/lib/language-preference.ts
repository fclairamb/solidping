/**
 * The visitor's language on a public status page (spec 2026-12-23-03).
 *
 * Resolution order, highest first: `?lang=`, the saved pick, the page's default
 * language, the browser's language, English.
 *
 * Only the language switcher writes the pick, keyed by organization AND page
 * slug: slugs are unique per organization only, and one host serves them all.
 * Storage can be blocked, full or absent (sandboxed embeds, private modes):
 * every access swallows its error, and the page still renders.
 */
import { resolveLang, supportedLanguage, type LanguageCode } from "./languages";

export function languageStorageKey(org: string, slug: string): string {
  return `solidping_status_lang:${org}/${slug}`;
}

/** The saved pick, or null. A value we do not support is ignored. */
export function readSavedLanguage(org: string, slug: string): LanguageCode | null {
  try {
    return supportedLanguage(localStorage.getItem(languageStorageKey(org, slug)));
  } catch {
    return null;
  }
}

export function saveLanguage(org: string, slug: string, code: LanguageCode): void {
  try {
    localStorage.setItem(languageStorageKey(org, slug), code);
  } catch {
    // Nothing to do: the pick still applies to this load.
  }
}

export interface LanguageSources {
  /** The raw `?lang=` value, null when absent. */
  query: string | null;
  saved: LanguageCode | null;
  /** False until the page payload has arrived. */
  pageLoaded: boolean;
  /** The page's default language, a stored free-form tag. */
  pageLanguage?: string;
  browserLanguage?: string;
}

/**
 * The language to apply, or null to leave the current one alone because the
 * page, which may set one, has not loaded yet.
 */
export function resolveStatusLanguage(sources: LanguageSources): LanguageCode | null {
  // Free text, resolved as the detector resolves it (unsupported is English).
  if (sources.query) return resolveLang(sources.query);
  if (sources.saved) return sources.saved;
  if (!sources.pageLoaded) return null;
  if (sources.pageLanguage) return resolveLang(sources.pageLanguage);
  return resolveLang(sources.browserLanguage);
}
