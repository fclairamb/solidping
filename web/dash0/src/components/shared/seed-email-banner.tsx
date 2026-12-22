import { useTranslation } from "react-i18next";
import { Link } from "@tanstack/react-router";
import { MailWarning } from "lucide-react";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { useDeploymentMode } from "@/api/public-config";
import { useAuth } from "@/contexts/AuthContext";
import { DEFAULT_ADMIN_EMAIL } from "@/lib/forced-password-change";

interface SeedEmailBannerProps {
  /** Org slug, for the profile link. */
  org: string;
}

/**
 * SeedEmailBanner tells an admin who still signs in with the published seed
 * address that no email reaches them: a self-hosted server sends nothing to it
 * (server `email.IsBlockedSeedAddress`). SaaS is exempt, and an unknown
 * deployment mode (still loading) shows nothing rather than flashing there.
 */
export function SeedEmailBanner({ org }: SeedEmailBannerProps) {
  const { t } = useTranslation(["org"]);
  const { user } = useAuth();
  const selfHosted = useDeploymentMode() === "self-hosted";

  if (
    !selfHosted ||
    !user ||
    user.impersonation ||
    user.isDemo ||
    user.email.trim().toLowerCase() !== DEFAULT_ADMIN_EMAIL
  ) {
    return null;
  }

  return (
    <Alert variant="warning" className="mb-3" data-testid="seed-email-banner">
      <MailWarning />
      <AlertTitle>{t("org:seedEmail.title")}</AlertTitle>
      <AlertDescription>
        <p>
          {t("org:seedEmail.description", { email: DEFAULT_ADMIN_EMAIL })}{" "}
          <Link
            to="/orgs/$org/account/profile"
            params={{ org }}
            className="underline"
            data-testid="seed-email-banner-link"
          >
            {t("org:seedEmail.link")}
          </Link>
        </p>
      </AlertDescription>
    </Alert>
  );
}
