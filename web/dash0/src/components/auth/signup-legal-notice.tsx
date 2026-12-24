import { Trans } from "react-i18next";
import { useDeploymentMode } from "@/api/public-config";

export const TERMS_URL = "https://www.solidping.io/terms";
export const PRIVACY_URL = "https://www.solidping.io/saas/privacy";

/**
 * The information given at signup (GDPR art. 13): which terms apply and where
 * the privacy policy is. Shown on the hosted service only: a self-hosted
 * operator is the controller of its own instance and publishes its own terms.
 */
export function SignupLegalNotice() {
  const mode = useDeploymentMode();
  if (mode !== "saas") {
    return null;
  }

  const linkClass = "text-primary underline underline-offset-4 hover:underline";

  return (
    <p className="mt-4 text-center text-xs text-muted-foreground" data-testid="signup-legal-notice">
      <Trans
        i18nKey="auth:signupLegalNotice"
        components={{
          terms: (
            <a href={TERMS_URL} target="_blank" rel="noreferrer" className={linkClass} data-testid="signup-terms-link" />
          ),
          privacy: (
            <a href={PRIVACY_URL} target="_blank" rel="noreferrer" className={linkClass} data-testid="signup-privacy-link" />
          ),
        }}
      />
    </p>
  );
}
