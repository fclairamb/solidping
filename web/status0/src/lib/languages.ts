/**
 * The languages status0 ships, the same set as the server and the dashboard
 * (see web/dash0/src/lib/languages.ts and server/internal/i18n/i18n.go).
 *
 * Labels are endonyms: each language is named in itself, so they are never
 * translated. A language is shown by its code ("PT-BR"), never by a flag.
 *
 * Portuguese ships as two regional catalogs and a bare `pt` (or a region we do
 * not ship) is European Portuguese, exactly as the server resolves it.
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

export type LanguageCode = (typeof LANGUAGES)[number]["code"];

/**
 * Table-driven resolution: one row per code, `isDefaultRegion` marks the code a
 * bare language tag ("pt") resolves to.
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

/**
 * The supported language a tag maps to ("fr-CA" -> "fr", "pt-AO" -> "pt-PT"),
 * or null when it is not one of ours. `?lang=` is free text, so this runs on
 * whatever a visitor put in the URL (and on the page's configured language).
 */
export function supportedLanguage(
  tag: string | undefined | null,
): LanguageCode | null {
  if (!tag) return null;
  const parts = tag.trim().replace(/_/g, "-").split("-");
  if (parts[0] === "") return null;
  const lang = parts[0].toLowerCase();
  // Drop a 4-letter script subtag and anything after it (zh-Hans-CN -> zh).
  const region =
    parts.length >= 2 && /^[a-z]{4}$/i.test(parts[1]) ? undefined : parts[1];
  const norm = region ? `${lang}-${region.toUpperCase()}` : lang;

  const exact = RESOLUTION_TABLE.find(
    (l) => l.code.toLowerCase() === norm.toLowerCase(),
  );
  if (exact) return exact.code;

  const rows = RESOLUTION_TABLE.filter((l) => l.lang === lang);
  if (rows.length === 0) return null;

  const withRegion = rows.find((l) => l.isDefaultRegion);
  return withRegion?.code ?? rows[0].code;
}

/** Like supportedLanguage, with English for anything else. */
export function resolveLang(tag: string | undefined | null): LanguageCode {
  return supportedLanguage(tag) ?? "en";
}
