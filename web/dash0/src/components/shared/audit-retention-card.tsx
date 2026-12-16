import { useState } from "react";
import { useTranslation } from "react-i18next";
import { AlertCircle, Check, Lock } from "lucide-react";

import { ApiError } from "@/api/client";
import { useUpdateOrgSettings, type OrgSettings } from "@/api/hooks";
import {
  retentionHorizon,
  retentionMode,
  retentionPresets,
  retentionRequestValue,
} from "@/lib/audit-retention";
import { Alert, AlertDescription } from "@/components/ui/alert";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

/**
 * "Audit log retention" (spec 2026-12-16-32): an owner keeps the
 * organization's audit events longer than the server window, up to the server
 * maximum. Read-only for an admin who is not an owner. Lowering it asks for
 * confirmation with the date before which events will be deleted.
 */
export function AuditRetentionCard({
  org,
  settings,
  canEdit,
}: {
  org: string;
  settings?: OrgSettings;
  canEdit: boolean;
}) {
  const { t } = useTranslation("org");
  const update = useUpdateOrgSettings(org);
  const current = settings?.auditRetentionDays ?? 0;
  const defaultDays = settings?.auditRetentionDefaultDays ?? 0;
  const maxDays = settings?.auditRetentionMaxDays ?? 0;
  const mode = retentionMode(defaultDays, maxDays);

  const [draft, setDraft] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);
  const [confirming, setConfirming] = useState(false);

  const value = draft ?? String(current);
  const wanted = Number(value);
  const validDraft =
    Number.isInteger(wanted) && wanted >= defaultDays && wanted <= maxDays && wanted !== current;

  const save = async () => {
    setConfirming(false);
    setError(null);
    setSaved(false);

    try {
      await update.mutateAsync({ auditRetentionDays: retentionRequestValue(wanted, defaultDays) });
      setDraft(null);
      setSaved(true);
      setTimeout(() => setSaved(false), 3000);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : t("settings.unexpectedError"));
    }
  };

  const submit = (event: React.FormEvent) => {
    event.preventDefault();
    if (!validDraft) return;
    if (wanted < current) {
      setConfirming(true);
      return;
    }
    void save();
  };

  const deletedBefore = retentionHorizon(wanted, new Date())?.toLocaleDateString() ?? "";

  return (
    <Card className="mt-6" data-testid="audit-retention-card">
      <CardHeader>
        <CardTitle>{t("settings.auditRetention.title")}</CardTitle>
        <CardDescription>
          {mode === "forever"
            ? t("settings.auditRetention.forever")
            : mode === "fixed"
              ? t("settings.auditRetention.fixed", { days: defaultDays })
              : t("settings.auditRetention.description", { days: defaultDays, max: maxDays })}
        </CardDescription>
      </CardHeader>
      {settings && mode !== "forever" && (
        <CardContent className="space-y-4">
          {error && (
            <Alert variant="destructive" data-testid="audit-retention-error">
              <AlertCircle className="h-4 w-4" />
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}

          {saved && (
            <Alert data-testid="audit-retention-saved">
              <Check className="h-4 w-4" />
              <AlertDescription>{t("settings.saved")}</AlertDescription>
            </Alert>
          )}

          <p className="text-sm" data-testid="audit-retention-current">
            {t("settings.auditRetention.current", { count: current })}
          </p>

          {mode === "raisable" && !canEdit && (
            <p
              className="flex items-center gap-1 text-xs text-muted-foreground"
              data-testid="audit-retention-owner-only"
            >
              <Lock className="h-3 w-3" />
              {t("settings.auditRetention.ownerOnly")}
            </p>
          )}

          {mode === "raisable" && canEdit && (
            <form onSubmit={submit} className="space-y-3" data-testid="audit-retention-form">
              <div className="space-y-2">
                <Label htmlFor="audit-retention-days">{t("settings.auditRetention.label")}</Label>
                <div className="flex flex-wrap items-center gap-2">
                  <Input
                    id="audit-retention-days"
                    type="number"
                    min={defaultDays}
                    max={maxDays}
                    value={value}
                    onChange={(event) => setDraft(event.target.value)}
                    className="w-32"
                    data-testid="audit-retention-input"
                  />
                  {retentionPresets(defaultDays, maxDays).map((days) => (
                    <Button
                      key={days}
                      type="button"
                      size="sm"
                      variant={wanted === days ? "default" : "outline"}
                      onClick={() => setDraft(String(days))}
                      data-testid={`audit-retention-preset-${days}`}
                    >
                      {t("settings.auditRetention.years", { count: Math.round(days / 365) })}
                    </Button>
                  ))}
                </div>
                <p className="text-xs text-muted-foreground">
                  {t("settings.auditRetention.range", { min: defaultDays, max: maxDays })}
                </p>
              </div>
              <Button
                type="submit"
                disabled={!validDraft || update.isPending}
                data-testid="audit-retention-save"
              >
                {t("settings.auditRetention.save")}
              </Button>
            </form>
          )}
        </CardContent>
      )}

      <AlertDialog open={confirming} onOpenChange={setConfirming}>
        <AlertDialogContent data-testid="audit-retention-confirm-dialog">
          <AlertDialogHeader>
            <AlertDialogTitle>{t("settings.auditRetention.confirmTitle")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("settings.auditRetention.confirmDescription", { date: deletedBefore })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel data-testid="audit-retention-confirm-cancel">
              {t("settings.auditRetention.cancel")}
            </AlertDialogCancel>
            <AlertDialogAction
              onClick={() => void save()}
              data-testid="audit-retention-confirm"
            >
              {t("settings.auditRetention.confirm")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Card>
  );
}
