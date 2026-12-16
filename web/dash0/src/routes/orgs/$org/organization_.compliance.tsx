import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { createFileRoute, Link } from "@tanstack/react-router";
import { toast } from "sonner";
import { AlertTriangle, ArrowLeft, Download, FileArchive, Loader2 } from "lucide-react";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { PermissionDenied } from "@/components/shared/error-views";
import { useAuth } from "@/contexts/AuthContext";
import { downloadEvidencePack, useOrgSettings } from "@/api/hooks";
import { periodCovered, retentionHorizon } from "@/lib/audit-retention";
import { MonitoringCoverageCard } from "@/components/compliance/monitoring-coverage";
import { EvidenceApiCard } from "@/components/compliance/evidence-api";
import {
  customRange,
  isValidRange,
  PACK_FILES,
  presetRange,
  type EvidencePackPreset,
} from "@/lib/evidence-pack";

// Beside the organization layout (the `organization_` escape), like the access
// review: a plain user gets "Permission Denied" here, never a redirect.
export const Route = createFileRoute("/orgs/$org/organization_/compliance")({
  component: CompliancePage,
});

const PRESETS: EvidencePackPreset[] = ["lastQuarter", "lastMonth", "lastYear", "custom"];

function CompliancePage() {
  const { t } = useTranslation("org");
  const { org } = Route.useParams();
  const { user, isLoading } = useAuth();
  const [preset, setPreset] = useState<EvidencePackPreset>("lastQuarter");
  const [customFrom, setCustomFrom] = useState("");
  const [customLast, setCustomLast] = useState("");
  const [downloading, setDownloading] = useState(false);

  const range = useMemo(
    () =>
      preset === "custom"
        ? customRange(customFrom, customLast)
        : presetRange(preset, new Date()),
    [preset, customFrom, customLast],
  );
  const valid = isValidRange(range);
  const { data: settings } = useOrgSettings(org, { enabled: !!user?.isAdmin });
  // Part of the period's audit log may already be deleted (spec 2026-12-16-32):
  // the pack would say so in its README, the page says it before generating.
  const retentionDays = settings?.auditRetentionDays ?? 0;
  const auditLogComplete = !valid || periodCovered(range.from, retentionDays, new Date());
  const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";

  if (isLoading) {
    return null;
  }

  if (!user?.isAdmin) {
    return <PermissionDenied org={org} />;
  }

  const download = async () => {
    setDownloading(true);
    try {
      await downloadEvidencePack(org, range, timezone);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t("compliance.downloadFailed"));
    } finally {
      setDownloading(false);
    }
  };

  return (
    <div className="space-y-4">
      <Link
        to="/orgs/$org/organization/members"
        params={{ org }}
        className="text-sm text-muted-foreground hover:text-foreground inline-flex items-center gap-1"
        data-testid="compliance-back-link"
      >
        <ArrowLeft className="h-3.5 w-3.5" />
        {t("layout.title")}
      </Link>

      <Card data-testid="compliance-period-card">
        <CardContent className="pt-[var(--card-pad,1.5rem)]">
          <div className="space-y-2">
            <div className="text-sm font-medium">{t("compliance.period")}</div>
            <div className="flex flex-wrap gap-2" data-testid="compliance-presets">
              {PRESETS.map((item) => (
                <Button
                  key={item}
                  type="button"
                  size="sm"
                  variant={preset === item ? "default" : "outline"}
                  onClick={() => setPreset(item)}
                  data-testid={`compliance-preset-${item}`}
                >
                  {t(`compliance.${item === "custom" ? "custom" : item}`)}
                </Button>
              ))}
            </div>

            {preset === "custom" && (
              <div className="grid gap-3 sm:grid-cols-2 sm:max-w-md">
                <label className="text-sm space-y-1">
                  <span>{t("compliance.from")}</span>
                  <Input
                    type="date"
                    value={customFrom}
                    onChange={(event) => setCustomFrom(event.target.value)}
                    data-testid="compliance-from"
                  />
                </label>
                <label className="text-sm space-y-1">
                  <span>{t("compliance.to")}</span>
                  <Input
                    type="date"
                    value={customLast}
                    onChange={(event) => setCustomLast(event.target.value)}
                    data-testid="compliance-to"
                  />
                </label>
              </div>
            )}

            <p className="text-sm text-muted-foreground" data-testid="compliance-range">
              {range.from && range.to ? `${range.from} → ${range.to}` : "—"}
            </p>
            {preset === "custom" && !valid && (customFrom || customLast) && (
              <p className="text-sm text-destructive" data-testid="compliance-invalid-range">
                {t("compliance.invalidRange")}
              </p>
            )}
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <FileArchive className="h-5 w-5" />
            {t("compliance.title")}
          </CardTitle>
          <CardDescription>{t("compliance.subtitle")}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-5">
          <Button
            onClick={() => void download()}
            disabled={!valid || downloading}
            className="w-full sm:w-auto"
            data-testid="compliance-download"
          >
            {downloading ? (
              <Loader2 className="h-4 w-4 mr-1 animate-spin" />
            ) : (
              <Download className="h-4 w-4 mr-1" />
            )}
            {downloading ? t("compliance.downloading") : t("compliance.download")}
          </Button>

          {!auditLogComplete && (
            <p
              className="flex items-start gap-1.5 text-sm text-amber-700 dark:text-amber-400"
              data-testid="compliance-retention-warning"
            >
              <AlertTriangle className="h-4 w-4 mt-0.5 shrink-0" />
              {t("compliance.retentionWarning", {
                days: retentionDays,
                date: retentionHorizon(retentionDays, new Date())?.toLocaleDateString() ?? "",
              })}
            </p>
          )}
          <p className="text-xs text-muted-foreground">{t("compliance.snapshotNote")}</p>

          <div className="space-y-2">
            <div className="text-sm font-medium">{t("compliance.filesTitle")}</div>
            <ul className="space-y-2 text-sm" data-testid="compliance-files">
              {PACK_FILES.map((file) => (
                <li
                  key={file.name}
                  className="flex flex-col sm:flex-row sm:gap-3"
                  data-testid="compliance-file"
                >
                  <code className="shrink-0 sm:w-44 text-xs font-mono">{file.name}</code>
                  <span className="text-muted-foreground">
                    {t(`compliance.files.${file.key}`)}
                  </span>
                </li>
              ))}
            </ul>
          </div>
        </CardContent>
      </Card>

      <MonitoringCoverageCard org={org} range={range} valid={valid} timezone={timezone} />

      <EvidenceApiCard org={org} />
    </div>
  );
}
