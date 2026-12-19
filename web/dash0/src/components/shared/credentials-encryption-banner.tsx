import { useTranslation } from "react-i18next";
import { ShieldAlert } from "lucide-react";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { useCredentialsEncryptionDisabled } from "@/api/hooks";
import { useAuth } from "@/contexts/AuthContext";

const SECURITY_DOCS = "https://docs.solidping.io/configuration/security";

/**
 * CredentialsEncryptionBanner tells a super admin that the instance runs with
 * no master key, so check credentials and integration tokens sit in plaintext
 * in the database. Only a super admin can fix it (an env var on the server),
 * so nobody else sees it. Setting the key encrypts the existing secrets at the
 * next start (SP_ENCRYPTION_AUTO_MIGRATE).
 */
export function CredentialsEncryptionBanner() {
  const { t } = useTranslation(["org"]);
  const { user } = useAuth();
  const isSuperAdmin = Boolean(user?.isSuperAdmin) && !user?.impersonation;
  const { data: disabled } = useCredentialsEncryptionDisabled(isSuperAdmin);

  if (!isSuperAdmin || !disabled) {
    return null;
  }

  return (
    <Alert variant="warning" className="mb-3" data-testid="credentials-encryption-banner">
      <ShieldAlert />
      <AlertTitle>{t("org:credentialsEncryption.title")}</AlertTitle>
      <AlertDescription>
        <p>
          {t("org:credentialsEncryption.description")}{" "}
          <a
            href={SECURITY_DOCS}
            className="underline"
            data-testid="credentials-encryption-banner-docs"
          >
            {t("org:credentialsEncryption.docs")}
          </a>
        </p>
      </AlertDescription>
    </Alert>
  );
}
