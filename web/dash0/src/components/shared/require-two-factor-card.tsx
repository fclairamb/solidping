import { useState } from "react";
import { useTranslation } from "react-i18next";
import { AlertCircle, Check, Lock } from "lucide-react";

import { ApiError } from "@/api/client";
import { useUpdateOrgSettings, type OrgSettings } from "@/api/hooks";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";

/**
 * "Require two-factor authentication" (spec 2026-12-13-10): one switch, the
 * count of members it blocks, the 409 refusals inline, and a locked switch
 * when the server enforces it everywhere.
 */
export function RequireTwoFactorCard({ org, settings }: { org: string; settings?: OrgSettings }) {
  const { t } = useTranslation("org");
  const update = useUpdateOrgSettings(org);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);

  const enforced = settings?.requireTwoFactorEnforcedByServer ?? false;
  const required = settings?.requireTwoFactor ?? false;
  const without = settings?.membersWithoutTwoFactor ?? 0;

  const onChange = async (next: boolean) => {
    setError(null);
    setSaved(false);

    try {
      await update.mutateAsync({ requireTwoFactor: next });
      setSaved(true);
      setTimeout(() => setSaved(false), 3000);
    } catch (err) {
      if (err instanceof ApiError && err.code === "TWO_FACTOR_REQUIRED_FOR_ACTOR") {
        setError(t("settings.requireTwoFactor.actorHasNoFactor"));
      } else if (err instanceof ApiError && err.code === "TWO_FACTOR_ENFORCED_BY_SERVER") {
        setError(t("settings.requireTwoFactor.enforced"));
      } else {
        setError(err instanceof ApiError ? err.message : t("settings.unexpectedError"));
      }
    }
  };

  return (
    <Card className="mt-6" data-testid="require-two-factor-card">
      <CardHeader>
        <CardTitle>{t("settings.requireTwoFactor.title")}</CardTitle>
        <CardDescription>{t("settings.requireTwoFactor.description")}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {error && (
          <Alert variant="destructive" data-testid="require-two-factor-error">
            <AlertCircle className="h-4 w-4" />
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}

        {saved && (
          <Alert data-testid="require-two-factor-saved">
            <Check className="h-4 w-4" />
            <AlertDescription>{t("settings.saved")}</AlertDescription>
          </Alert>
        )}

        <div className="flex items-start justify-between gap-4">
          <div className="space-y-1">
            <Label htmlFor="require-two-factor-switch">{t("settings.requireTwoFactor.label")}</Label>
            <p className="text-xs text-muted-foreground" data-testid="require-two-factor-members">
              {required
                ? t("settings.requireTwoFactor.blocked", { count: without })
                : t("settings.requireTwoFactor.wouldBlock", { count: without })}
            </p>
            {enforced && (
              <p
                className="flex items-center gap-1 text-xs text-muted-foreground"
                data-testid="require-two-factor-enforced"
              >
                <Lock className="h-3 w-3" />
                {t("settings.requireTwoFactor.enforced")}
              </p>
            )}
          </div>
          <Switch
            id="require-two-factor-switch"
            checked={required}
            onCheckedChange={onChange}
            disabled={enforced || update.isPending || !settings}
            data-testid="require-two-factor-switch"
          />
        </div>
      </CardContent>
    </Card>
  );
}
