import { useTranslation } from "react-i18next";
import { AlertTriangle } from "lucide-react";
import type { Check, RegionDefinition } from "@/api/hooks";
import { useAuth } from "@/contexts/AuthContext";
import { formatDuration } from "@/lib/check-detail-format";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { CheckRegionOutageBanner } from "@/components/shared/region-outage-banner";
import { NeedsResealAlert } from "@/components/checks/needs-reseal-alert";
import { RegionWarningsAlert } from "@/components/checks/region-warnings-alert";
import { CheckRegionalIssueBanner } from "@/components/checks/regional-issue-banner";

/**
 * The warnings shown above a check's summary cards: credentials to re-seal,
 * region warnings and outages, and a schedule that eats its runner slot.
 */
export function CheckDetailNotices({
  org,
  check,
  regions,
  periodMs,
}: {
  org: string;
  check: Check;
  regions: RegionDefinition[] | undefined;
  periodMs: number | undefined;
}) {
  const { t } = useTranslation(["checks", "common"]);
  const { user: authUser } = useAuth();

  return (
    <>
      {/* Needs-re-seal warning (spec 2026-07-16-02): this check runs in a
          private location and its sealed credentials no longer match that
          location's active agents. An admin re-seals them on a peer agent
          that can open them (spec 2026-11-10-03), or re-saves them (Edit). */}
      <NeedsResealAlert needsReseal={check.needsReseal} org={org} checkUid={check.uid} canRewrap={!!authUser?.isAdmin} />
      {check.secretsEncryption === "browser" && (
        <div>
          <Badge variant="secondary" data-testid="check-browser-sealed-badge">
            {t("checks:sealing.detailBadge")}
          </Badge>
        </div>
      )}
      <RegionWarningsAlert warnings={check.regionWarnings} />

      {/* Region outage (spec 2026-09-25-03): a region this check runs from is
          offline. Blind (every region down) means the check is not running at
          all — the "No data" status is our outage, not the target's. */}
      <CheckRegionOutageBanner check={check} regions={regions} />

      {/* Regional issue (spec 2026-09-25-10): some, but fewer than the
          quorum, of the check's regions are failing. The status reads
          `warning` and no incident opens; this says which regions and why. */}
      <CheckRegionalIssueBanner check={check} regions={regions} />

      {/* Duty-cycle warning (spec 2026-07-01-04 D3): the check's execution
          cost eats >= 50% of a runner slot — nudge toward a longer period. */}
      {check.scheduling && check.scheduling.dutyCyclePct >= 50 && (
        <Alert variant="warning" data-testid="duty-cycle-warning">
          <AlertTriangle />
          <AlertTitle>
            {t("checks:detail.dutyCycle.title", {
              duty: check.scheduling.dutyCyclePct,
            })}
          </AlertTitle>
          <AlertDescription>
            {t("checks:detail.dutyCycle.description", {
              cost: formatDuration(check.scheduling.costEwmaMs),
              period: periodMs
                ? formatDuration(periodMs)
                : (check.period ?? ""),
              duty: check.scheduling.dutyCyclePct,
            })}
          </AlertDescription>
        </Alert>
      )}
    </>
  );
}
