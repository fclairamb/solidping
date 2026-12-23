import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { setAnalyticsConsent } from "@/lib/analytics-consent";

/** The hosted service's cookie policy, dashboard section. */
export const COOKIE_POLICY_URL = "https://www.solidping.io/legal/cookies#hosted-dashboard";

interface AnalyticsConsentBannerProps {
  /** Links our cookie policy only on the hosted service: a self-hosted operator publishes its own. */
  hosted: boolean;
  /** Renders in the flow instead of fixed to the corner (design reference). */
  inline?: boolean;
}

/**
 * The product-analytics consent question (see `lib/analytics-consent`). One
 * question, two equal buttons side by side: refusing is as easy as accepting
 * and changes nothing in the dashboard. The answer is kept for 6 months and
 * can be changed later in Account → Profile.
 */
export function AnalyticsConsentBanner({ hosted, inline = false }: AnalyticsConsentBannerProps) {
  const { t } = useTranslation("common");

  return (
    <div
      role="dialog"
      aria-modal="false"
      aria-labelledby="analytics-consent-title"
      data-testid="analytics-consent-banner"
      className={cn(
        "max-w-xl rounded-xl border bg-card p-4 text-card-foreground shadow-lg",
        !inline && "fixed inset-x-4 bottom-[calc(1rem+var(--safe-bottom))] z-50 mx-auto sm:inset-x-auto sm:right-4",
      )}
    >
      <p id="analytics-consent-title" className="text-sm font-semibold">
        {t("analyticsConsent.title")}
      </p>
      <p className="mt-1 text-sm text-muted-foreground">
        {t("analyticsConsent.body")}{" "}
        {hosted && (
          <a
            href={COOKIE_POLICY_URL}
            target="_blank"
            rel="noreferrer"
            className="underline underline-offset-2"
            data-testid="analytics-consent-policy-link"
          >
            {t("analyticsConsent.policy")}
          </a>
        )}
      </p>
      <div className="mt-3 grid grid-cols-2 gap-2">
        <Button
          variant="outline"
          className="min-h-11"
          onClick={() => !inline && setAnalyticsConsent("denied")}
          data-testid="analytics-consent-refuse"
        >
          {t("analyticsConsent.refuse")}
        </Button>
        <Button
          variant="outline"
          className="min-h-11"
          onClick={() => !inline && setAnalyticsConsent("granted")}
          data-testid="analytics-consent-accept"
        >
          {t("analyticsConsent.accept")}
        </Button>
      </div>
    </div>
  );
}
