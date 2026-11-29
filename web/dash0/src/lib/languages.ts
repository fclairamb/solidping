/**
 * The languages dash0 ships, which are also the languages the server writes
 * emails in (spec 2026-10-21-01). Labels are endonyms: each language is named
 * in itself, so they are never translated. A language is shown by its code
 * ("EN"), never by a flag: a flag is a country, and a language is spoken in
 * many (issue #1113). Flags stay for regions.
 */
export const LANGUAGES = [
  { code: "en", label: "English" },
  { code: "fr", label: "Français" },
  { code: "de", label: "Deutsch" },
  { code: "es", label: "Español" },
  { code: "zh", label: "简体中文" },
] as const;

export type LanguageCode = (typeof LANGUAGES)[number]["code"];

/**
 * The supported language a tag maps to ("fr-FR" -> "fr"), or null when it is
 * not one of ours. Same rule as the server's i18n.Normalize.
 */
export function supportedLanguage(tag: string | undefined | null): LanguageCode | null {
  const prefix = tag?.split("-")[0]?.trim().toLowerCase();
  return LANGUAGES.find((l) => l.code === prefix)?.code ?? null;
}

/** Like supportedLanguage, with English for anything else. */
export function resolveLang(tag: string | undefined | null): LanguageCode {
  return supportedLanguage(tag) ?? "en";
}

/** The browser's IANA timezone, or undefined when it reports none. */
export function browserTimezone(): string | undefined {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || undefined;
  } catch {
    return undefined;
  }
}
