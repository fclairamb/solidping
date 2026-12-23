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
  { code: "ru", label: "Русский" },
  { code: "pl", label: "Polski" },
  { code: "ja", label: "日本語" },
  { code: "ko", label: "한국어" },
  { code: "it", label: "Italiano" },
  { code: "uk", label: "Українська" },
  { code: "pt-BR", label: "Português (Brasil)" },
  { code: "pt-PT", label: "Português (Portugal)" },
] as const;

/**
 * Table-driven resolution: one row per code, `isDefaultRegion` marks the code a
 * bare language tag ("pt") resolves to. A third regional variant later needs
 * only a row here.
 */
const RESOLUTION_TABLE: readonly {
  code: LanguageCode;
  lang: string;
  isDefaultRegion?: boolean;
}[] = [
  { code: "en", lang: "en" },
  { code: "fr", lang: "fr" },
  { code: "de", lang: "de" },
  { code: "es", lang: "es" },
  { code: "zh", lang: "zh" },
  { code: "ru", lang: "ru" },
  { code: "pl", lang: "pl" },
  { code: "ja", lang: "ja" },
  { code: "ko", lang: "ko" },
  { code: "it", lang: "it" },
  { code: "uk", lang: "uk" },
  { code: "pt-BR", lang: "pt" },
  { code: "pt-PT", lang: "pt", isDefaultRegion: true },
];

export type LanguageCode = (typeof LANGUAGES)[number]["code"];

/**
 * The supported language a tag maps to ("fr-FR" -> "fr", "pt-AO" -> "pt-PT"),
 * or null when it is not one of ours. Same rule as the server's i18n.Normalize:
 * a lang-REGION code matches exactly; otherwise the primary subtag resolves to
 * its default region (pt -> pt-PT) when one exists, else to the bare code.
 */
export function supportedLanguage(tag: string | undefined | null): LanguageCode | null {
  if (!tag) return null;
  const parts = tag.trim().replace(/_/g, "-").split("-");
  if (parts[0] === "") return null;
  const lang = parts[0].toLowerCase();
  // Drop a 4-letter script subtag and anything after it (zh-Hans-CN -> zh).
  const region = parts.length >= 2 && /^[a-z]{4}$/i.test(parts[1]) ? undefined : parts[1];
  const norm = region ? `${lang}-${region.toUpperCase()}` : lang;
  // Exact match wins.
  const exact = RESOLUTION_TABLE.find((l) => l.code.toLowerCase() === norm.toLowerCase());
  if (exact) return exact.code;
  const rows = RESOLUTION_TABLE.filter((l) => l.lang === lang);
  if (rows.length === 0) return null;
  // A bare "pt" resolves to its default region; a regional tag (pt-AO) also
  // lands on the default region when the exact code is not shipped.
  const withRegion = rows.find((l) => l.isDefaultRegion);
  return withRegion?.code ?? rows[0].code;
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
