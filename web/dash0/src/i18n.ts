import i18n from "i18next";
import { initReactI18next } from "react-i18next";
import LanguageDetector from "i18next-browser-languagedetector";
import { consumeLanguageQuery } from "./lib/language-query";
import { resolveLang } from "./lib/languages";
import en_account from "./locales/en/account.json";
import en_auth from "./locales/en/auth.json";
import en_badges from "./locales/en/badges.json";
import en_checks from "./locales/en/checks.json";
import en_common from "./locales/en/common.json";
import en_dashboard from "./locales/en/dashboard.json";
import en_dependencies from "./locales/en/dependencies.json";
import en_dependencyTree from "./locales/en/dependency-tree.json";
import en_discovery from "./locales/en/discovery.json";
import en_escalation from "./locales/en/escalation.json";
import en_events from "./locales/en/events.json";
import en_feedback from "./locales/en/feedback.json";
import en_incidents from "./locales/en/incidents.json";
import en_integrations from "./locales/en/integrations.json";
import en_jobs from "./locales/en/jobs.json";
import en_maintenanceWindows from "./locales/en/maintenanceWindows.json";
import en_nav from "./locales/en/nav.json";
import en_oncall from "./locales/en/oncall.json";
import en_org from "./locales/en/org.json";
import en_server from "./locales/en/server.json";
import en_slos from "./locales/en/slos.json";
import en_statusPages from "./locales/en/statusPages.json";
import en_statusUpdates from "./locales/en/statusUpdates.json";
import en_support from "./locales/en/support.json";

// English is the fallback language and stays in the main chunk. fr, de, es,
// zh, ru, pl, ja, ko, it, uk, pt-BR and pt-PT each live in one lazily loaded chunk (all namespaces
// together), so a visitor only downloads and parses the language they use.
type Bundle = Record<string, Record<string, unknown>>;

export const localeLoaders: Record<string, () => Promise<{ default: Bundle }>> = {
  fr: () => import("./locales/bundles/fr"),
  de: () => import("./locales/bundles/de"),
  es: () => import("./locales/bundles/es"),
  zh: () => import("./locales/bundles/zh"),
  ru: () => import("./locales/bundles/ru"),
  pl: () => import("./locales/bundles/pl"),
  ja: () => import("./locales/bundles/ja"),
  ko: () => import("./locales/bundles/ko"),
  it: () => import("./locales/bundles/it"),
  uk: () => import("./locales/bundles/uk"),
  "pt-BR": () => import("./locales/bundles/pt-BR"),
  "pt-PT": () => import("./locales/bundles/pt-PT"),
};

const loaded = new Map<string, Promise<void>>();

/** Loads a language's translations (once). Rejects if the chunk fails; a failed attempt is retried next time. */
export function loadLanguage(lng: string): Promise<void> {
  // Resolve first: pt-BR loads the pt-BR bundle, pt and pt-PT load pt-PT,
  // fr-CA loads fr — the same rule the server applies.
  const code = resolveLang(lng);
  const loader = localeLoaders[code];
  if (!loader) return Promise.resolve();
  let p = loaded.get(code);
  if (!p) {
    p = loader().then((mod) => {
      for (const [ns, data] of Object.entries(mod.default)) {
        i18n.addResourceBundle(code, ns, data, true, true);
      }
    });
    p = p.catch((err) => {
      loaded.delete(code);
      throw err;
    });
    loaded.set(code, p);
  }
  return p;
}

const enResources = {
  account: en_account,
  auth: en_auth,
  badges: en_badges,
  checks: en_checks,
  common: en_common,
  dashboard: en_dashboard,
  dependencies: en_dependencies,
  dependencyTree: en_dependencyTree,
  discovery: en_discovery,
  escalation: en_escalation,
  events: en_events,
  feedback: en_feedback,
  incidents: en_incidents,
  integrations: en_integrations,
  jobs: en_jobs,
  maintenanceWindows: en_maintenanceWindows,
  nav: en_nav,
  oncall: en_oncall,
  org: en_org,
  server: en_server,
  slos: en_slos,
  statusPages: en_statusPages,
  statusUpdates: en_statusUpdates,
  support: en_support,
};

// Keep <html lang> on the language actually rendered (index.html ships "en").
// A stale lang makes the browser offer to auto-translate a page already in the
// visitor's language, and the translator's DOM edits crash React's
// reconciliation (removeChild NotFoundError). resolvedLanguage is the shipped
// language in use: "fr" for fr-CA, "en" for a language the app lacks.
i18n.on("languageChanged", () => {
  if (typeof document === "undefined") return;
  document.documentElement.lang = i18n.resolvedLanguage ?? "en";
});

const LANGUAGE_STORAGE_KEY = "solidping_language";

// `?lang=fr` on any dashboard URL picks the language: it is stored where the
// detector looks first, and the parameter leaves the address bar.
const queryLanguage = consumeLanguageQuery(LANGUAGE_STORAGE_KEY);

const initPromise = i18n
  .use(LanguageDetector)
  .use(initReactI18next)
  .init({
    resources: { en: enResources },
    ...(queryLanguage ? { lng: queryLanguage } : {}),
    defaultNS: "common",
    fallbackLng: "en",
    interpolation: { escapeValue: false },
    react: { useSuspense: false },
    detection: {
      order: ["localStorage", "navigator"],
      lookupLocalStorage: LANGUAGE_STORAGE_KEY,
      caches: ["localStorage"],
    },
  });

// changeLanguage resolves only once the target language's chunk is loaded. If
// the load fails it rejects and the current language stays active.
const originalChangeLanguage = i18n.changeLanguage.bind(i18n);
i18n.changeLanguage = (async (lng?: string, callback?: Parameters<typeof originalChangeLanguage>[1]) => {
  // Normalize before switching: the bundle is registered under the resolved
  // code ("pt-PT"), so the language passed to i18next must be the same code.
  const code = lng ? resolveLang(lng) : undefined;
  if (code) await loadLanguage(code);
  return originalChangeLanguage(code, callback);
}) as typeof i18n.changeLanguage;

const LOAD_TIMEOUT_MS = 2000;

/**
 * Resolves once the detected language is ready to render. If its chunk fails
 * or takes longer than ~2 s, English is rendered rather than a blank page.
 */
export const i18nReady: Promise<void> = initPromise.then(async () => {
  const detected = i18n.language;
  if (!detected || resolveLang(detected) === "en") return;
  const load = i18n.changeLanguage(detected).then(() => undefined);
  const timeout = new Promise<void>((resolve) => setTimeout(resolve, LOAD_TIMEOUT_MS));
  try {
    await Promise.race([load, timeout]);
  } catch {
    // Keep English.
  }
});

export default i18n;
