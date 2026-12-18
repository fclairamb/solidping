import { useTranslation } from "react-i18next";
import { ShieldAlert } from "lucide-react";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { ApiError } from "@/api/client";

/**
 * Integration writes are admin-only (GHSA-jccr-gw48-wq9m): a member sees the
 * integrations but not the controls that change them. This note replaces
 * those controls so the missing buttons are explained.
 */
export function IntegrationsAdminOnlyNote({ testId }: { testId: string }) {
  const { t } = useTranslation("integrations");

  return (
    <Alert data-testid={testId}>
      <ShieldAlert className="h-4 w-4" />
      <AlertDescription>
        <span className="font-medium">{t("permissionDenied", { ns: "common" })}</span>{" "}
        {t("adminOnlyNote")}
      </AlertDescription>
    </Alert>
  );
}

/** True when a mutation failed because the caller is not an org admin. */
export function isPermissionDenied(err: unknown): boolean {
  return err instanceof ApiError && err.status === 403;
}

/**
 * Chat webhook URLs, header values and signing secrets are credentials: the
 * API returns them in full to org admins only and masks them for everybody
 * else (`masked: true`, spec 2026-12-18-13). This note says why the settings
 * below show "https://hooks.slack.com/…" instead of the real value.
 */
export function IntegrationMaskedNote() {
  const { t } = useTranslation("integrations");

  return (
    <Alert data-testid="integration-masked-note">
      <ShieldAlert className="h-4 w-4" />
      <AlertDescription>{t("maskedNote")}</AlertDescription>
    </Alert>
  );
}
