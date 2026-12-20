import { useEffect } from "react";
import { useTranslation } from "react-i18next";
import { resolveLang } from "@/lib/languages";

/**
 * Sets the i18n language based on priority:
 * 1. ?lang= query parameter (handled by i18next-browser-languagedetector)
 * 2. Status page's configured language from the API
 * 3. Browser language (handled by i18next-browser-languagedetector)
 */
export function useLanguageFromPage(pageLanguage?: string) {
  const { i18n } = useTranslation();

  useEffect(() => {
    // If ?lang= is in the URL, the detector already handled it — don't override
    const params = new URLSearchParams(window.location.search);
    if (params.has("lang")) return;

    // Use the page's configured language if available. It is a stored free-form
    // tag: resolve it the way the server does, so "pt" is pt-PT and "pt-br" is
    // pt-BR, and an unsupported value lands on English instead of a raw key.
    if (pageLanguage) {
      const resolved = resolveLang(pageLanguage);
      if (i18n.resolvedLanguage !== resolved) {
        i18n.changeLanguage(resolved);
      }
    }
  }, [pageLanguage, i18n]);
}
