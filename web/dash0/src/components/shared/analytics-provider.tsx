import { useEffect, useState } from "react";
import { fetchPublicConfig, initAnalytics, isAnalyticsEnabled } from "@/lib/analytics";
import {
  ANALYTICS_CONSENT_EVENT,
  analyticsConsentGiven,
  analyticsNotRefused,
  shouldAskAnalyticsConsent,
} from "@/lib/analytics-consent";
import { AnalyticsConsentBanner } from "@/components/shared/analytics-consent-banner";

/**
 * Boots product analytics.
 *
 * Mounted once from the root route. It reads `GET /api/v1/config` and, ONLY if
 * that reports PostHog as enabled AND the visitor accepted analytics (no Do
 * Not Track / Global Privacy Control, see `lib/analytics-consent`), dynamically
 * imports and initializes `posthog-js`. Without an answer yet it shows the
 * consent banner; refusing leaves the dashboard unchanged. On a deployment
 * with no PostHog credentials this component performs exactly one same-origin
 * request and nothing else: no banner, no analytics chunk, no third-party host.
 * With `posthog.require_consent` off the banner is skipped and analytics load
 * unless the visitor opted out from their profile or sends DNT/GPC.
 */
export function AnalyticsProvider() {
  const [configured, setConfigured] = useState(false);
  const [ask, setAsk] = useState(false);
  const [hosted, setHosted] = useState(false);

  useEffect(() => {
    let cancelled = false;

    const boot = async () => {
      const config = await fetchPublicConfig();
      if (cancelled) return;
      if (!isAnalyticsEnabled(config)) {
        await initAnalytics(config);
        return;
      }
      setConfigured(true);
      setHosted(config?.deploymentMode === "saas");
      if (config?.posthog?.requireConsent === false) {
        // The operator turned the question off: analytics load unless the
        // visitor opted out from their profile or sends DNT/GPC.
        if (analyticsNotRefused()) await initAnalytics(config);
        return;
      }
      if (analyticsConsentGiven()) {
        await initAnalytics(config);
        return;
      }
      setAsk(shouldAskAnalyticsConsent());
    };

    const onConsent = (event: Event) => {
      setAsk(false);
      if ((event as CustomEvent).detail === "granted") void boot();
    };

    window.addEventListener(ANALYTICS_CONSENT_EVENT, onConsent);
    void boot();

    return () => {
      cancelled = true;
      window.removeEventListener(ANALYTICS_CONSENT_EVENT, onConsent);
    };
  }, []);

  if (!configured || !ask) return null;

  return <AnalyticsConsentBanner hosted={hosted} />;
}
