import i18n, { type InitOptions } from "i18next";
import { initReactI18next } from "react-i18next";
import LanguageDetector from "i18next-browser-languagedetector";
import { resolveLang } from "./lib/languages";
import enStatus from "./locales/en/status.json";
import frStatus from "./locales/fr/status.json";
import deStatus from "./locales/de/status.json";
import esStatus from "./locales/es/status.json";
import zhStatus from "./locales/zh/status.json";
import ruStatus from "./locales/ru/status.json";
import plStatus from "./locales/pl/status.json";
import jaStatus from "./locales/ja/status.json";
import koStatus from "./locales/ko/status.json";
import itStatus from "./locales/it/status.json";
import ukStatus from "./locales/uk/status.json";
import ptBRStatus from "./locales/pt-BR/status.json";
import ptPTStatus from "./locales/pt-PT/status.json";

/**
 * Exported so a test can boot a throwaway instance with the exact options the
 * app uses: the resolution below is easy to break silently (`t()` falls back to
 * English instead of throwing).
 */
export const i18nOptions: InitOptions = {
  resources: {
    en: { status: enStatus },
    fr: { status: frStatus },
    de: { status: deStatus },
    es: { status: esStatus },
    zh: { status: zhStatus },
    ru: { status: ruStatus },
    pl: { status: plStatus },
    ja: { status: jaStatus },
    ko: { status: koStatus },
    it: { status: itStatus },
    uk: { status: ukStatus },
    "pt-BR": { status: ptBRStatus },
    "pt-PT": { status: ptPTStatus },
  },
  defaultNS: "status",
  fallbackLng: { pt: ["pt-PT"], default: ["en"] },
  // `?lang=` is free text: only the supported languages are accepted, and a
  // regional variant (fr-CA) resolves to its language (fr). Bare `pt` resolves
  // to pt-PT; anything else falls back to English instead of reaching Intl as
  // an invalid tag.
  //
  // nonExplicitSupportedLngs MUST stay off: it makes i18next look a regional
  // tag up under its base language ("pt-BR" -> "pt"), which has no resource
  // here, so every Portuguese visitor silently got English. The region is
  // resolved by convertDetectedLanguage instead.
  supportedLngs: ["en", "fr", "de", "es", "zh", "ru", "pl", "ja", "ko", "it", "uk", "pt-BR", "pt-PT"],
  nonExplicitSupportedLngs: false,
  interpolation: { escapeValue: false },
  detection: {
    order: ["querystring", "navigator"],
    lookupQuerystring: "lang",
    // Canonicalise before i18next sees the tag: "pt" and "pt-AO" become
    // "pt-PT", "pt-br" becomes "pt-BR", an unsupported tag becomes "en".
    convertDetectedLanguage: (lng: string) => resolveLang(lng),
  },
};

i18n.use(LanguageDetector).use(initReactI18next).init(i18nOptions);

export default i18n;
