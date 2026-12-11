/**
 * Consent for dashboard product analytics (PostHog).
 *
 * PostHog in the dashboard sets cookies and records session replays, which
 * the ePrivacy rules (in France, article 82 of the loi Informatique et
 * Libertés as read by the CNIL) only allow after the visitor agreed. So the
 * dashboard never loads posthog-js until this module says yes:
 *
 * - Do Not Track or Global Privacy Control in the browser counts as a refusal,
 *   and the question is never asked.
 * - Otherwise the answer is kept in `localStorage` under
 *   {@link ANALYTICS_CONSENT_KEY} with the date it was given. It lasts
 *   {@link CONSENT_MAX_AGE_MS} (6 months), after which the question comes back.
 * - Refusing changes nothing else in the dashboard.
 *
 * Server-side product events (signup, first check, ...) are not covered by
 * this: they set nothing in the browser and are keyed to a pseudonymous id.
 */

export const ANALYTICS_CONSENT_KEY = "solidping_analytics_consent";

/** Six months, the period the CNIL recommends for keeping a consent choice. */
export const CONSENT_MAX_AGE_MS = 182 * 24 * 60 * 60 * 1000;

export type AnalyticsConsent = "granted" | "denied";

interface StoredConsent {
  value: AnalyticsConsent;
  at: string;
}

type StorageLike = Pick<Storage, "getItem" | "setItem" | "removeItem">;

interface NavigatorLike {
  doNotTrack?: string | null;
  globalPrivacyControl?: boolean;
}

function defaultStorage(): StorageLike | null {
  try {
    return typeof window !== "undefined" ? window.localStorage : null;
  } catch {
    return null;
  }
}

function defaultNavigator(): NavigatorLike | null {
  return typeof navigator !== "undefined" ? (navigator as NavigatorLike) : null;
}

/** True when the browser sends Do Not Track or Global Privacy Control. */
export function browserRefusesTracking(nav: NavigatorLike | null = defaultNavigator()): boolean {
  if (!nav) return false;
  const windowDnt =
    typeof window !== "undefined" ? (window as unknown as { doNotTrack?: string | null }).doNotTrack : undefined;
  const dnt = nav.doNotTrack ?? windowDnt;
  return dnt === "1" || dnt === "yes" || nav.globalPrivacyControl === true;
}

/**
 * The stored answer, or null when there is none, it cannot be read, or it is
 * older than {@link CONSENT_MAX_AGE_MS}.
 */
export function readAnalyticsConsent(
  storage: StorageLike | null = defaultStorage(),
  now: number = Date.now(),
): AnalyticsConsent | null {
  if (!storage) return null;
  let raw: string | null;
  try {
    raw = storage.getItem(ANALYTICS_CONSENT_KEY);
  } catch {
    return null;
  }
  if (!raw) return null;
  try {
    const parsed = JSON.parse(raw) as Partial<StoredConsent>;
    if (parsed.value !== "granted" && parsed.value !== "denied") return null;
    const at = Date.parse(parsed.at ?? "");
    if (Number.isNaN(at) || now - at > CONSENT_MAX_AGE_MS) return null;
    return parsed.value;
  } catch {
    return null;
  }
}

/** Stores the visitor's answer with today's date. */
export function writeAnalyticsConsent(
  value: AnalyticsConsent,
  storage: StorageLike | null = defaultStorage(),
  now: Date = new Date(),
): void {
  if (!storage) return;
  try {
    storage.setItem(ANALYTICS_CONSENT_KEY, JSON.stringify({ value, at: now.toISOString() } satisfies StoredConsent));
  } catch {
    // Storage full or blocked: the question will simply be asked again.
  }
}

/**
 * Whether analytics may load now: a stored "granted" and no DNT/GPC signal.
 */
export function analyticsConsentGiven(
  storage: StorageLike | null = defaultStorage(),
  nav: NavigatorLike | null = defaultNavigator(),
  now: number = Date.now(),
): boolean {
  if (browserRefusesTracking(nav)) return false;
  return readAnalyticsConsent(storage, now) === "granted";
}

/**
 * Whether analytics may load on a deployment that does not require consent
 * (posthog.require_consent = false): yes unless the visitor opted out from
 * their profile or the browser sends Do Not Track / Global Privacy Control.
 */
export function analyticsNotRefused(
  storage: StorageLike | null = defaultStorage(),
  nav: NavigatorLike | null = defaultNavigator(),
  now: number = Date.now(),
): boolean {
  if (browserRefusesTracking(nav)) return false;
  return readAnalyticsConsent(storage, now) !== "denied";
}

/** Whether the consent question should be shown (no answer yet, no DNT/GPC). */
export function shouldAskAnalyticsConsent(
  storage: StorageLike | null = defaultStorage(),
  nav: NavigatorLike | null = defaultNavigator(),
  now: number = Date.now(),
): boolean {
  if (browserRefusesTracking(nav)) return false;
  return readAnalyticsConsent(storage, now) === null;
}

/**
 * Removes what posthog-js left in the browser (its `ph_*` cookies and
 * `localStorage` / `sessionStorage` keys), used when consent is withdrawn.
 */
export function clearAnalyticsStorage(): void {
  if (typeof window === "undefined") return;
  for (const store of [window.localStorage, window.sessionStorage]) {
    try {
      const keys: string[] = [];
      for (let i = 0; i < store.length; i++) {
        const key = store.key(i);
        if (key && (key.startsWith("ph_") || key.startsWith("__ph"))) keys.push(key);
      }
      for (const key of keys) store.removeItem(key);
    } catch {
      // Blocked storage: nothing to clear.
    }
  }
  if (typeof document === "undefined") return;
  for (const cookie of document.cookie.split(";")) {
    const name = cookie.split("=")[0]?.trim();
    if (!name || !name.startsWith("ph_")) continue;
    const expired = `${name}=; expires=Thu, 01 Jan 1970 00:00:00 GMT; path=/`;
    document.cookie = expired;
    document.cookie = `${expired}; domain=${window.location.hostname}`;
    document.cookie = `${expired}; domain=.${window.location.hostname.split(".").slice(-2).join(".")}`;
  }
}

/** Event dispatched on `window` when the stored answer changes. */
export const ANALYTICS_CONSENT_EVENT = "solidping:analytics-consent";

/** Stores the answer and tells the provider (and any open settings card). */
export function setAnalyticsConsent(value: AnalyticsConsent): void {
  writeAnalyticsConsent(value);
  if (typeof window !== "undefined") {
    window.dispatchEvent(new CustomEvent(ANALYTICS_CONSENT_EVENT, { detail: value }));
  }
}
