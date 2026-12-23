import { useTranslation } from "react-i18next";
import type { Locale } from "date-fns";
import { de, enUS, es, fr, ja, ko, pl, it as dateFnsIt, ptBR, pt, ru, uk as dateFnsUk, zhCN } from "date-fns/locale";
import { resolveLang } from "./languages";

const LOCALES: Record<string, Locale> = {
  en: enUS,
  fr,
  de,
  es,
  zh: zhCN,
  ru,
  pl,
  ja,
  ko,
  it: dateFnsIt,
  uk: dateFnsUk,
  "pt-BR": ptBR,
  "pt-PT": pt,
};

/** Maps an i18n language code (e.g. "fr", "fr-CA", "pt-AO") to a date-fns locale. */
export function dateFnsLocale(language?: string): Locale {
  return LOCALES[resolveLang(language)] ?? enUS;
}

/** date-fns locale matching the current dashboard language. */
export function useDateFnsLocale(): Locale {
  const { i18n } = useTranslation();
  return dateFnsLocale(i18n.resolvedLanguage ?? i18n.language);
}
