import { useTranslation } from "react-i18next";
import { Clock } from "lucide-react";
import type { Check } from "@/api/hooks";
import { parseSteps, STEPS_OUTPUT_KEY } from "@/lib/check-steps";
import { Badge } from "@/components/ui/badge";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
} from "@/components/ui/card";
import { HttpTimingCard } from "@/components/checks/http-timing-card";
import { StoredResultSteps } from "@/components/checks/stored-result-steps";
import { DNSBL_OUTPUT_KEYS } from "@/components/checks/dnsbl-card";
import {
  JSON_ASSERTION_RESULT_OUTPUT_KEY,
  HEADER_ASSERTION_RESULT_OUTPUT_KEY,
  BODY_ASSERTION_RESULT_OUTPUT_KEY,
} from "@/components/checks/json-assertion-result-card";

// The result-output key reporting which address family the probe used, and the
// config key pinning it. Kept next to each other so the pair can't drift.
const IP_VERSION_OUTPUT_KEY = "ip_version";
// Stamped when a dual-stack probe only got through on its fallback family.
const IP_FALLBACK_OUTPUT_KEY = "ip_fallback";

// The two passive-evaluation output keys that are pure bookkeeping: the
// self-declaration the worker stamps and the uid it points at (spec
// 2026-09-02-04). Both are filtered out of the header's raw Output dump.
const EVALUATION_ROW_MARKER_KEY = "evaluation";
const EVALUATION_LAST_SIGNAL_UID_KEY = "lastSignalResultUid";
const IP_VERSION_CONFIG_KEY = "ipVersion";

/** The "Last result" card of the check detail page. */
export function CheckLastResultCard({
  org,
  checkUid,
  check,
}: {
  org: string;
  checkUid: string;
  check: Check;
}) {
  const { t } = useTranslation(["checks", "common"]);

  // The address family the last probe actually used, and the one the check asks
  // for. Showing both is the point: "pinned to IPv6, resolved IPv6" is a
  // verified IPv6 path, while a check with no pin only ever tells you which
  // family it happened to land on — an IPv4 result is not evidence that IPv6
  // works. See the `ipVersion` option (spec 2026-08-09-02).
  const resolvedIpVersion =
    typeof check.lastResult?.output?.[IP_VERSION_OUTPUT_KEY] === "string"
      ? (check.lastResult.output[IP_VERSION_OUTPUT_KEY] as string)
      : null;
  const ipFallbackRaw = check.lastResult?.output?.[IP_FALLBACK_OUTPUT_KEY];
  const ipFallback =
    ipFallbackRaw && typeof ipFallbackRaw === "object"
      ? (ipFallbackRaw as {
          failed?: string;
          reason?: string;
          after_ms?: number;
        })
      : null;
  const pinnedIpVersionRaw = check.config?.[IP_VERSION_CONFIG_KEY];
  const pinnedIpVersion =
    typeof pinnedIpVersionRaw === "string" &&
    pinnedIpVersionRaw !== "" &&
    pinnedIpVersionRaw !== "auto"
      ? pinnedIpVersionRaw
      : null;

  return (
    <Card>
      <CardHeader>
        <h2 className="font-semibold leading-none tracking-tight">{t("checks:detail.lastResult")}</h2>
        <CardDescription>
          {t("checks:detail.lastResultDescription")}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {check.lastResult ? (
          <>
            <div className="flex items-center gap-2 text-sm text-muted-foreground">
              <Clock className="h-4 w-4" />
              {check.lastResult.timestamp
                ? new Date(check.lastResult.timestamp).toLocaleString()
                : t("checks:detail.unknown")}
            </div>
            {check.type === "http" && (
              <HttpTimingCard metrics={check.lastResult.metrics} bare />
            )}
            {check.lastResult.metrics && (
              <div>
                <div className="text-sm font-medium text-muted-foreground mb-2">
                  {t("checks:detail.metricsLabel")}
                </div>
                <div className="bg-muted rounded-md p-3 text-sm font-mono">
                  {Object.entries(check.lastResult.metrics).map(
                    ([key, value]) => (
                      <div key={key} className="flex gap-2">
                        <span className="text-muted-foreground">
                          {key}:
                        </span>
                        <span>
                          {typeof value === "number"
                            ? Math.round(value * 100) / 100
                            : JSON.stringify(value)}
                        </span>
                      </div>
                    ),
                  )}
                </div>
              </div>
            )}
            {resolvedIpVersion && (
              <div
                className="flex flex-wrap items-center gap-2 text-sm"
                data-testid="last-result-ip-version"
              >
                <span className="text-muted-foreground">
                  {t("checks:detail.ipVersionLabel")}:
                </span>
                <Badge variant="secondary">{resolvedIpVersion}</Badge>
                <span className="text-xs text-muted-foreground">
                  {pinnedIpVersion
                    ? t("checks:detail.ipVersionPinned", {
                        version: pinnedIpVersion,
                      })
                    : t("checks:detail.ipVersionAuto")}
                </span>
              </div>
            )}
            {ipFallback && (
              <div
                className="flex flex-wrap items-center gap-2 text-sm"
                data-testid="result-ip-fallback"
              >
                <span className="text-muted-foreground">
                  {t("checks:detail.ipFallbackLabel")}:
                </span>
                <Badge variant="outline">{ipFallback.failed}</Badge>
                <span className="text-xs text-muted-foreground">
                  {t("checks:detail.ipFallbackDetail", {
                    reason: ipFallback.reason ?? "",
                    ms: ipFallback.after_ms ?? 0,
                  })}
                </span>
              </div>
            )}
            {parseSteps(check.lastResult.output).length > 0 && (
              <StoredResultSteps
                org={org}
                checkUid={checkUid}
                steps={parseSteps(check.lastResult.output)}
                timestamp={check.lastResult.timestamp}
                durationMs={check.lastResult.durationMs}
              />
            )}
            {check.lastResult.output &&
              Object.keys(check.lastResult.output).length > 0 && (
                <div>
                  <div className="text-sm font-medium text-muted-foreground mb-2">
                    {t("checks:detail.outputLabel")}
                  </div>
                  <div className="bg-muted rounded-md p-3 text-sm font-mono max-h-32 overflow-auto">
                    {Object.entries(check.lastResult.output)
                      // The SSL chain + soonest-expiring details, the DNSBL
                      // zone/code fields and the resolved address family
                      // each get their own presentation; don't repeat them
                      // as raw JSON.
                      .filter(
                        ([key]) =>
                          key !== "chain" &&
                          key !== "soonestExpiring" &&
                          key !== STEPS_OUTPUT_KEY &&
                          key !== IP_VERSION_OUTPUT_KEY &&
                          key !== IP_FALLBACK_OUTPUT_KEY &&
                          key !== JSON_ASSERTION_RESULT_OUTPUT_KEY &&
                          key !== BODY_ASSERTION_RESULT_OUTPUT_KEY &&
                          key !== HEADER_ASSERTION_RESULT_OUTPUT_KEY &&
                          // Bookkeeping a passive evaluation row stamps on
                          // itself (spec 2026-09-02-04). "evaluation: true"
                          // and a bare uid are noise here; the badge on the
                          // Recent Results rows below is what conveys the
                          // row kind. message + lastSignalAt still show.
                          key !== EVALUATION_ROW_MARKER_KEY &&
                          key !== EVALUATION_LAST_SIGNAL_UID_KEY &&
                          !(
                            DNSBL_OUTPUT_KEYS as readonly string[]
                          ).includes(key),
                      )
                      .map(([key, value]) => (
                        <div key={key} className="flex gap-2">
                          <span className="text-muted-foreground">
                            {key}:
                          </span>
                          <span>
                            {typeof value === "string"
                              ? value
                              : JSON.stringify(value)}
                          </span>
                        </div>
                      ))}
                  </div>
                </div>
              )}
          </>
        ) : (
          <p className="text-muted-foreground">
            {t("checks:detail.noResults")}
          </p>
        )}
      </CardContent>
    </Card>
  );
}
