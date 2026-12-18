import { useTranslation } from "react-i18next";
import type { Check, RegionDefinition } from "@/api/hooks";
import { flappingSummaryParams } from "@/lib/flap-summary";
import { parsePeriodMs } from "@/lib/check-detail-format";
import { Badge } from "@/components/ui/badge";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { CheckStatusBadge } from "@/components/checks/sample";
import {
  CheckTypeBadge,
  CheckTypeIcon,
} from "@/components/shared/check-type-identity";
import { formatDurationCoarse } from "@/components/shared/relative-time";
import { TunnelDependents, TunnelVia } from "@/components/checks/tunnel-detail";
import {
  DeliverySources,
  DeliveryVia,
} from "@/components/checks/smtp-delivery-detail";
import {
  EmailEndpoint,
  HeartbeatEndpoint,
} from "@/components/checks/check-endpoints";
import { AIAuthoredDetail } from "@/components/checks/ai-authored-detail";
import { CheckConfigView } from "@/components/checks/check-config-view";
import {
  RegionFreshnessList,
  StaleSince,
} from "@/components/checks/check-freshness";
import { CheckPlacementDetail } from "@/components/checks/check-placement";
import { allowedHostsOf, envOf, resolveAllowedHosts } from "@/lib/allowed-hosts";

/** A js check's allowed hosts, resolved against its env (spec 2026-12-17-33). */
function AllowedHostsDetail({ check }: { check: Check }) {
  const { t } = useTranslation("checks");
  if (check.type !== "js") return null;
  const config = (check.config ?? {}) as Record<string, unknown>;
  const entries = allowedHostsOf(config);
  if (entries.length === 0) return null;
  const resolved = resolveAllowedHosts(entries, envOf(config));
  return (
    <div>
      <div className="text-sm font-medium text-muted-foreground">{t("misc.jsAllowedHosts")}</div>
      <div className="flex flex-wrap gap-1" data-testid="check-detail-allowed-hosts">
        {resolved.hosts.map((host) => (
          <Badge key={host} variant="outline" className="font-mono" data-testid="check-detail-allowed-host">
            {host}
          </Badge>
        ))}
      </div>
      {resolved.unresolved.length > 0 && (
        <div className="text-xs text-destructive mt-1" data-testid="check-detail-allowed-hosts-unresolved">
          {t("misc.jsAllowedHostsUnresolved", { entries: resolved.unresolved.join(", ") })}
        </div>
      )}
    </div>
  );
}

/** The "Configuration" card of the check detail page. */
export function CheckConfigurationCard({
  org,
  check,
  regions,
}: {
  org: string;
  check: Check;
  regions: RegionDefinition[] | undefined;
}) {
  const { t } = useTranslation(["checks", "common"]);
  const headerStatus = check.status ?? check.lastResult?.status;
  const headerPeriodMs = parsePeriodMs(check.period);
  const flapSummary = flappingSummaryParams(check);

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("checks:detail.configuration")}</CardTitle>
        <CardDescription>
          {t("checks:detail.configurationDescription")}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {check.description && (
          <div>
            <div className="text-sm font-medium text-muted-foreground">
              {t("checks:detail.descriptionLabel")}
            </div>
            <div data-testid="check-detail-description">
              {check.description}
            </div>
          </div>
        )}
        <div>
          <div className="text-sm font-medium text-muted-foreground">
            {t("checks:detail.typeLabel")}
          </div>
          <div className="flex items-center gap-1.5">
            <CheckTypeIcon type={check.type} />
            <CheckTypeBadge type={check.type} />
          </div>
        </div>
        {check.period && (
          <div>
            <div className="text-sm font-medium text-muted-foreground">
              {t("checks:detail.checkInterval")}
            </div>
            {/* Same wording as the header ("Every 10s"), never the raw
                HH:MM:SS wire format. */}
            <div>
              {headerPeriodMs != null
                ? t("checks:detail.every", {
                    period: formatDurationCoarse(headerPeriodMs),
                  })
                : check.period}
            </div>
          </div>
        )}
        {/* Placement + regions + per-region last result + the automatic
            moves (spec 2026-09-25-06). */}
        <CheckPlacementDetail
          org={org}
          check={check}
          regions={regions}
        />
        <TunnelVia org={org} check={check} />
        <TunnelDependents org={org} check={check} />
        <DeliveryVia org={org} check={check} />
        <DeliverySources org={org} check={check} />
        <div>
          <div className="text-sm font-medium text-muted-foreground">
            {t("checks:detail.statusLabel")}
          </div>
          <div className="flex items-center gap-2">
            <CheckStatusBadge
              check={check}
              status={
                headerStatus || t("checks:detail.unknown").toLowerCase()
              }
            />
            {check.enabled === false && (
              <Badge variant="outline">{t("checks:detail.disabled")}</Badge>
            )}
            <StaleSince check={check} />
          </div>
        </div>
        <RegionFreshnessList check={check} regions={regions} />
        {flapSummary && (
          <div>
            <div className="text-sm font-medium text-muted-foreground">
              {t("checks:detail.flapping")}
            </div>
            <div data-testid="check-flapping-summary" className="text-sm">
              {flapSummary.multiplier !== undefined
                ? t("checks:detail.flappingSummary", {
                    count: flapSummary.count,
                    window: flapSummary.window,
                    multiplier: flapSummary.multiplier,
                    effective: flapSummary.effective,
                  })
                : t("checks:detail.flappingSummaryImmediate", {
                    count: flapSummary.count,
                    window: flapSummary.window,
                  })}
            </div>
          </div>
        )}
        <AIAuthoredDetail org={org} check={check} />
        <AllowedHostsDetail check={check} />
        {check.config && Object.keys(check.config).length > 0 && (
          <div>
            <div className="text-sm font-medium text-muted-foreground mb-2">
              {t("checks:detail.configuration")}
            </div>
            <CheckConfigView check={check} />
          </div>
        )}
        {check.labels && Object.keys(check.labels).length > 0 && (
          <div>
            <div className="text-sm font-medium text-muted-foreground mb-2">
              {t("checks:detail.labelsLabel")}
            </div>
            <div className="flex gap-1 flex-wrap">
              {Object.entries(check.labels).map(([key, value]) => (
                <Badge key={key} variant="outline">
                  {key}: {value}
                </Badge>
              ))}
            </div>
          </div>
        )}
        {check.type === "heartbeat" && (check.config?.token as string) && (
          <HeartbeatEndpoint org={org} check={check} />
        )}
        {check.type === "email" && (check.config?.token as string) && (
          <EmailEndpoint check={check} />
        )}
      </CardContent>
    </Card>
  );
}
