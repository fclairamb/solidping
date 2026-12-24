import { useEffect } from "react";
import { useTranslation } from "react-i18next";
import { readSavedLanguage, resolveStatusLanguage } from "@/lib/language-preference";

/**
 * Sets the i18n language of a public status page, in the order of
 * resolveStatusLanguage: `?lang=`, the visitor's saved pick, the page's default
 * language, the browser's language, English. It never writes the pick.
 *
 * `routeSlug` is undefined on the default-page routes, where the slug is only
 * known once the page resolves. Where it is known, the saved pick applies
 * before the page has loaded (loading, locked and not-found states included).
 */
export function useLanguageFromPage(
  org: string,
  routeSlug: string | undefined,
  page: { slug: string; language?: string } | undefined,
) {
  const { i18n } = useTranslation();
  // The page's own slug, so both addresses of a page share one pick.
  const slug = page?.slug ?? routeSlug;
  const pageLoaded = page !== undefined;
  const pageLanguage = page?.language;

  useEffect(() => {
    const code = resolveStatusLanguage({
      query: new URLSearchParams(window.location.search).get("lang"),
      saved: slug ? readSavedLanguage(org, slug) : null,
      pageLoaded,
      pageLanguage,
      browserLanguage: navigator.languages?.[0] ?? navigator.language,
    });
    if (code && i18n.resolvedLanguage !== code) {
      i18n.changeLanguage(code);
    }
  }, [org, slug, pageLoaded, pageLanguage, i18n]);
}
