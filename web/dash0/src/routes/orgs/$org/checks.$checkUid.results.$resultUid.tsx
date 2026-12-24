import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { HttpTimingCard } from "@/components/checks/http-timing-card";
import { useTranslation } from "react-i18next";
import { useDocumentTitle } from "@/lib/use-document-title";
import { ArrowLeft, AlertTriangle, ChevronLeft, ChevronRight } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { StatusBadge } from "@/components/shared/status-badge";
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableRow } from "@/components/ui/table";
import { CollapsibleSection } from "@/components/ui/collapsible-section";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { QueryErrorView } from "@/components/shared/error-views";
import { DnsblCard, DNSBL_OUTPUT_KEYS } from "@/components/checks/dnsbl-card";
import { EmailDeliveryCard, EMAIL_DELIVERY_OUTPUT_KEYS } from "@/components/checks/email-delivery-card";
import { SslChainCard } from "@/components/checks/ssl-chain-card";
import { DockerRestartLoopCard } from "@/components/checks/docker-restart-loop-card";
import { VendorStatusCard } from "@/components/checks/vendor-status-card";
import {
  BodyAssertionResultCard,
  HeaderAssertionResultCard,
  JsonAssertionResultCard,
  BODY_ASSERTION_RESULT_OUTPUT_KEY,
  HEADER_ASSERTION_RESULT_OUTPUT_KEY,
  JSON_ASSERTION_RESULT_OUTPUT_KEY,
} from "@/components/checks/json-assertion-result-card";
import {
  EvaluationCard,
  EVALUATION_OUTPUT_KEYS,
  isEvaluationOutput,
} from "@/components/checks/evaluation-card";
import { useResult, useRegions, useCheck, type OrgResultDetail, type ResultFallbackInfo } from "@/api/hooks";
import { ResultTracerouteCard } from "@/components/incidents/traceroute-card";
import { regionDisplayLabel } from "@/lib/region-label";

export const Route = createFileRoute(
  "/orgs/$org/checks/$checkUid/results/$resultUid",
)({
  validateSearch: (search: Record<string, unknown>) => ({
    // Narrows the previous/next neighbor scope to match the region the
    // Recent Results table was filtered to (region) when the row was
    // clicked; preserved across prev/next so stepping stays in-region.
    region: typeof search.region === "string" ? search.region : undefined,
  }),
  component: ResultDetailPage,
});


// Output keys rendered by a dedicated card below (as on the check page), and
// therefore kept out of the raw Output dump.
const RESULT_CARD_OUTPUT_KEYS = [
  "chain",
  "soonestExpiring",
  JSON_ASSERTION_RESULT_OUTPUT_KEY,
  BODY_ASSERTION_RESULT_OUTPUT_KEY,
  HEADER_ASSERTION_RESULT_OUTPUT_KEY,
] as const;

function formatPercent(v?: number): string {
  if (v === undefined || v === null) return "-";
  return `${v.toFixed(2)} %`;
}

function formatMetric(name: string, value: unknown): string {
  if (value === null || value === undefined) return "-";
  if (typeof value !== "number") return String(value);

  const lower = name.toLowerCase();
  if (lower.endsWith("_pct")) return `${value.toFixed(2)} %`;

  const isDuration = lower.includes("duration") || lower.includes("latency") || lower.endsWith("_ms");
  if ((lower.endsWith("_min") || lower.endsWith("_max") || lower.endsWith("_avg")) && isDuration) {
    return `${value.toFixed(2)} ms`;
  }

  if (isDuration) return `${value.toFixed(2)} ms`;

  return value.toFixed(2);
}

// One Output table cell: scalars read as text, nested values keep their JSON
// shape so nothing is flattened away.
function OutputValue({ value }: { value: unknown }) {
  if (value === null || value === undefined) {
    return <span className="text-muted-foreground">-</span>;
  }
  if (typeof value === "object") {
    return (
      <pre className="max-h-64 max-w-full overflow-auto whitespace-pre-wrap break-all rounded-md bg-muted p-2 font-mono text-xs">
        {JSON.stringify(value, null, 2)}
      </pre>
    );
  }
  return <code className="font-mono break-all">{String(value)}</code>;
}

function formatDate(iso?: string): string {
  if (!iso) return "-";
  return new Date(iso).toLocaleString();
}

function FallbackBanner({
  fallback,
  data,
  t,
}: {
  fallback: ResultFallbackInfo;
  data: OrgResultDetail;
  t: ReturnType<typeof useTranslation>["t"];
}) {
  const reasonKey =
    fallback.reason === "rolled_up_to_hour"
      ? "checks:resultDetail.fallback.rolledUpToHour"
      : fallback.reason === "rolled_up_to_day"
        ? "checks:resultDetail.fallback.rolledUpToDay"
        : "checks:resultDetail.fallback.rolledUpToMonth";

  return (
    <div className="rounded-md border border-yellow-500/30 bg-yellow-500/10 p-4">
      <div className="flex items-start gap-3">
        <AlertTriangle className="h-5 w-5 mt-0.5 text-yellow-600 dark:text-yellow-500" />
        <div className="space-y-1 text-sm">
          <div className="font-medium">{t("checks:resultDetail.fallback.title")}</div>
          <div>
            {t(reasonKey, {
              start: formatDate(data.periodStart),
              end: formatDate(data.periodEnd),
              ts: formatDate(fallback.requestedAt),
            })}
          </div>
          <div className="text-muted-foreground">
            {t("checks:resultDetail.fallback.originalUid", { uid: fallback.requestedUid })}
          </div>
        </div>
      </div>
    </div>
  );
}

function ResultDetailPage() {
  const { t } = useTranslation(["checks", "common"]);
  const navigate = useNavigate();
  const { org, checkUid, resultUid } = Route.useParams();
  const { region } = Route.useSearch();
  const { data, isLoading, error, refetch } = useResult(org, checkUid, resultUid, { region });
  // The result carries the raw region slug; show the friendly
  // "{emoji} {name}" label from the region definitions (raw-slug fallback).
  const { data: regionsData } = useRegions(org);
  // Only for the evaluation explainer's noun ("not a heartbeat" vs "not an
  // email"). Shares the canonical ["check", org, uid] cache entry with the
  // check page, so arriving from it costs no extra request.
  const { data: check } = useCheck(org, checkUid);
  // The h1 reads "Result <short-uid>"; keep the tab title in step.
  useDocumentTitle(
    `${t("checks:resultDetail.title")} ${data?.uid?.slice(0, 8) ?? resultUid.slice(0, 8)}`,
  );

  if (isLoading) {
    return (
      <div className="space-y-6 max-w-3xl">
        <div className="flex items-center gap-4">
          <Skeleton className="h-10 w-10 rounded" />
          <Skeleton className="h-8 w-64" />
        </div>
        <Skeleton className="h-32 rounded-lg" />
        <Skeleton className="h-48 rounded-lg" />
      </div>
    );
  }

  if (error) {
    return (
      <QueryErrorView
        error={error}
        org={org}
        resource={t("checks:resultDetail.title")}
        backTo="/orgs/$org/checks/$checkUid"
        backLabel={t("checks:resultDetail.back")}
        onRetry={() => refetch()}
      />
    );
  }

  if (!data) return null;

  const isAggregate = data.periodType && data.periodType !== "raw";

  // Caller metadata (heartbeat checks) gets its own "Caller" card below —
  // strip those keys from the raw Output dump so nothing is duplicated. The
  // heartbeat "data" key (caller-supplied structured body, server-observed
  // fields deliberately excluded — see heartbeat/service.go) gets its own
  // "Data" card and is stripped from the raw dump too.
  const { userAgent, remoteAddr, httpMethod, data: heartbeatData, ...remainingOutput } = data.output ?? {};
  const callerUserAgent = typeof userAgent === "string" && userAgent ? userAgent : undefined;
  const callerRemoteAddr = typeof remoteAddr === "string" && remoteAddr ? remoteAddr : undefined;
  const callerHttpMethod = typeof httpMethod === "string" && httpMethod ? httpMethod : undefined;
  const hasCallerInfo = Boolean(callerUserAgent || callerRemoteAddr || callerHttpMethod);
  const dataEntries =
    heartbeatData && typeof heartbeatData === "object" && !Array.isArray(heartbeatData)
      ? Object.entries(heartbeatData as Record<string, unknown>)
      : [];

  // A scheduler-written row for a passive check (spec 2026-09-02-04): it is
  // NOT a heartbeat, and saying so is the whole point — the raw JSON dump it
  // used to fall through to ({"message":"Heartbeat received","lastSignalAt":…})
  // read as "the caller was never recorded".
  const isEvaluation = isEvaluationOutput(
    data.output as Record<string, unknown> | undefined,
  );
  // DNSBL zone/code fields get a dedicated DnsblCard below (human-readable
  // status codes), and the send-mode SMTP attribution fields get
  // EmailDeliveryCard; drop both from the raw JSON dump so nothing is shown
  // twice. On an evaluation row the EvaluationCard renders every key it owns
  // — `message` included — so those go too, which leaves the Output card with
  // nothing to show and makes it disappear entirely. The SSL chain and the
  // HTTP assertion trees get the same dedicated cards as on the check page,
  // so they leave the dump too.
  const rawDump = Object.fromEntries(
    Object.entries(remainingOutput).filter(
      ([key]) =>
        !(RESULT_CARD_OUTPUT_KEYS as readonly string[]).includes(key) &&
        !(DNSBL_OUTPUT_KEYS as readonly string[]).includes(key) &&
        !(EMAIL_DELIVERY_OUTPUT_KEYS as readonly string[]).includes(key) &&
        !(
          isEvaluation &&
          ((EVALUATION_OUTPUT_KEYS as readonly string[]).includes(key) ||
            key === "message")
        ),
    ),
  );

  const goToResult = (targetResultUid: string) =>
    navigate({
      to: "/orgs/$org/checks/$checkUid/results/$resultUid",
      params: { org, checkUid, resultUid: targetResultUid },
      search: { region },
    });

  return (
    <div className="space-y-6 max-w-3xl">
      <div className="flex items-center gap-2">
        <Button
          variant="ghost"
          size="icon"
          aria-label={t("common:back")}
          onClick={() =>
            navigate({
              to: "/orgs/$org/checks/$checkUid",
              params: { org, checkUid },
              search: { graphPeriod: undefined, graphFull: undefined, region: undefined },
            })
          }
        >
          <ArrowLeft className="h-4 w-4" />
        </Button>
        <h1 className="text-xl font-semibold tracking-tight sm:text-2xl">
          {t("checks:resultDetail.title")} {data.uid?.slice(0, 8) ?? ""}
        </h1>
        {data.status && (
          <StatusBadge status={data.status} />
        )}
        {data.periodType && (
          <Badge variant="outline">{data.periodType}</Badge>
        )}
        {isEvaluation && (
          <Badge variant="secondary" data-testid="result-evaluation-badge">
            {t("checks:resultDetail.evaluation.badge")}
          </Badge>
        )}
        <div className="ml-auto flex gap-1">
          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="icon"
                aria-label={t("checks:resultDetail.previousResult")}
                disabled={!data.previousUid}
                data-testid="result-nav-previous"
                onClick={() => data.previousUid && goToResult(data.previousUid)}
              >
                <ChevronLeft className="h-4 w-4" />
              </Button>
            </TooltipTrigger>
            <TooltipContent>{t("checks:resultDetail.previousResult")}</TooltipContent>
          </Tooltip>
          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="icon"
                aria-label={t("checks:resultDetail.nextResult")}
                disabled={!data.nextUid}
                data-testid="result-nav-next"
                onClick={() => data.nextUid && goToResult(data.nextUid)}
              >
                <ChevronRight className="h-4 w-4" />
              </Button>
            </TooltipTrigger>
            <TooltipContent>{t("checks:resultDetail.nextResult")}</TooltipContent>
          </Tooltip>
        </div>
      </div>

      {data.fallback && <FallbackBanner fallback={data.fallback} data={data} t={t} />}

      <Card>
        <CardHeader>
          <CardTitle className="text-base">{t("checks:resultDetail.period")}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-2 text-sm">
          <div>
            <span className="text-muted-foreground">{t("checks:resultDetail.period")}: </span>
            <code className="font-mono">{formatDate(data.periodStart)}</code>
            {data.periodEnd && (
              <>
                {" – "}
                <code className="font-mono">{formatDate(data.periodEnd)}</code>
              </>
            )}
          </div>
          {data.region && (
            <div>
              <span className="text-muted-foreground">{t("checks:resultDetail.region")}: </span>
              <code className="font-mono">
                {regionDisplayLabel(regionsData?.regions, data.region)}
              </code>
            </div>
          )}
          {data.durationMs !== undefined && (
            <div>
              <span className="text-muted-foreground">{t("checks:resultDetail.duration")}: </span>
              <code className="font-mono">{data.durationMs.toFixed(2)} ms</code>
            </div>
          )}
          {(data.durationMinMs !== undefined || data.durationMaxMs !== undefined) && (
            <div className="flex gap-4">
              {data.durationMinMs !== undefined && (
                <span>
                  <span className="text-muted-foreground">{t("checks:resultDetail.durationMin")}: </span>
                  <code className="font-mono">{data.durationMinMs.toFixed(2)} ms</code>
                </span>
              )}
              {data.durationMaxMs !== undefined && (
                <span>
                  <span className="text-muted-foreground">{t("checks:resultDetail.durationMax")}: </span>
                  <code className="font-mono">{data.durationMaxMs.toFixed(2)} ms</code>
                </span>
              )}
            </div>
          )}
        </CardContent>
      </Card>

      {/* Path diagnostics (spec 2026-08-21-10). Only a RAW failing probe can
          have opened an incident, so the lookup behind this is gated on
          exactly that — a passing probe and an aggregated row never query. */}
      <ResultTracerouteCard
        org={org}
        checkUid={data.checkUid ?? checkUid}
        resultUid={resultUid}
        enabled={!isAggregate && data.status !== "up"}
      />

      {isAggregate && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("checks:resultDetail.availability")}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2 text-sm">
            {data.totalChecks !== undefined && (
              <div>
                <span className="text-muted-foreground">{t("checks:resultDetail.totalChecks")}: </span>
                <code className="font-mono">{data.totalChecks}</code>
              </div>
            )}
            {data.successfulChecks !== undefined && (
              <div>
                <span className="text-muted-foreground">{t("checks:resultDetail.successfulChecks")}: </span>
                <code className="font-mono">{data.successfulChecks}</code>
              </div>
            )}
            {data.availabilityPct !== undefined && (
              <div>
                <span className="text-muted-foreground">{t("checks:resultDetail.availability")}: </span>
                <code className="font-mono">{formatPercent(data.availabilityPct)}</code>
              </div>
            )}
          </CardContent>
        </Card>
      )}

      {check?.type === "http" && <HttpTimingCard metrics={data.metrics} />}

      {data.metrics && Object.keys(data.metrics).length > 0 && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("checks:resultDetail.metrics")}</CardTitle>
          </CardHeader>
          <CardContent>
            <div className="grid grid-cols-1 md:grid-cols-2 gap-2 text-sm">
              {Object.entries(data.metrics).map(([key, value]) => (
                <div key={key} className="flex justify-between gap-4 border-b py-1 last:border-0">
                  <span className="text-muted-foreground">{key}</span>
                  <code className="font-mono">{formatMetric(key, value)}</code>
                </div>
              ))}
            </div>
          </CardContent>
        </Card>
      )}

      <EvaluationCard
        org={org}
        checkUid={checkUid}
        checkType={check?.type}
        output={data.output as Record<string, unknown> | undefined}
        // A rollup starts at its bucket, not when the evaluation ran.
        periodStart={isAggregate ? undefined : data.periodStart}
      />

      {hasCallerInfo && (
        <Card data-testid="caller-card">
          <CardHeader>
            <CardTitle className="text-base">{t("checks:resultDetail.caller")}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2 text-sm">
            {callerUserAgent && (
              <div>
                <span className="text-muted-foreground">{t("checks:resultDetail.callerUserAgent")}: </span>
                <code className="font-mono break-all">{callerUserAgent}</code>
              </div>
            )}
            {callerRemoteAddr && (
              <div>
                <span className="text-muted-foreground">{t("checks:resultDetail.callerRemoteAddr")}: </span>
                <code className="font-mono">{callerRemoteAddr}</code>
              </div>
            )}
            {callerHttpMethod && (
              <div>
                <span className="text-muted-foreground">{t("checks:resultDetail.callerHttpMethod")}: </span>
                <code className="font-mono">{callerHttpMethod}</code>
              </div>
            )}
          </CardContent>
        </Card>
      )}

      {dataEntries.length > 0 && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("checks:resultDetail.data")}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2 text-sm">
            {dataEntries.map(([key, value]) => (
              <div key={key} className="flex justify-between gap-4 border-b py-1 last:border-0">
                <span className="text-muted-foreground">{key}</span>
                {value !== null && typeof value === "object" ? (
                  <pre className="max-w-full overflow-auto rounded-md bg-muted p-2 text-xs">
                    {JSON.stringify(value, null, 2)}
                  </pre>
                ) : (
                  <code className="font-mono break-all">{String(value)}</code>
                )}
              </div>
            ))}
          </CardContent>
        </Card>
      )}

      {/* The same output cards as the check page renders for its last
          result, so a single result reads the same way. */}
      {check?.type === "ssl" && (
        <SslChainCard output={data.output as Record<string, unknown> | undefined} />
      )}
      {check?.type === "docker" && (
        <DockerRestartLoopCard output={data.output as Record<string, unknown> | undefined} />
      )}
      {check?.type === "vendor-status" && (
        <VendorStatusCard output={data.output as Record<string, unknown> | undefined} />
      )}
      <JsonAssertionResultCard output={data.output as Record<string, unknown> | undefined} />
      <HeaderAssertionResultCard output={data.output as Record<string, unknown> | undefined} />
      <BodyAssertionResultCard output={data.output as Record<string, unknown> | undefined} />

      <DnsblCard output={data.output as Record<string, unknown> | undefined} />
      <EmailDeliveryCard org={org} output={data.output as Record<string, unknown> | undefined} />

      {rawDump && Object.keys(rawDump).length > 0 && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("checks:resultDetail.output")}</CardTitle>
          </CardHeader>
          <CardContent>
            <Table data-testid="result-output">
              <TableBody>
                {Object.entries(rawDump).map(([key, value]) => (
                  <TableRow key={key}>
                    <TableCell className="w-1/3 align-top font-medium text-muted-foreground break-all">
                      {key}
                    </TableCell>
                    <TableCell className="align-top">
                      <OutputValue value={value} />
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </CardContent>
        </Card>
      )}

      {/* The whole result as the API returns it, cards and filtering aside:
          collapsed at the bottom, for when a card hides a detail. */}
      <CollapsibleSection
        title={t("checks:resultDetail.rawResult")}
        summary={t("checks:resultDetail.rawResultSummary")}
        data-testid="result-raw-toggle"
      >
        <pre className="max-h-96 overflow-auto rounded-md bg-muted p-3 text-xs" data-testid="result-raw">
          {JSON.stringify(data, null, 2)}
        </pre>
      </CollapsibleSection>
    </div>
  );
}
