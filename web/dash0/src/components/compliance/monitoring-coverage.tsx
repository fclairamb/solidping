// The "Monitoring coverage" card of the Compliance page (spec 2026-12-16-31):
// four tiles and four lists over GET /orgs/:org/monitoring-coverage. Routing,
// policies and members are a snapshot of now; the disabled checks cover the
// period picked on the page.
import { useMemo, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "@tanstack/react-router";
import { toast } from "sonner";
import {
  AlertCircle,
  BellOff,
  Download,
  Loader2,
  PowerOff,
  ShieldAlert,
  ShieldCheck,
  UserX,
} from "lucide-react";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { CollapsibleSection } from "@/components/ui/collapsible-section";
import { KpiTile } from "@/components/shared/kpi-tile";
import { CheckTypeBadge } from "@/components/shared/check-type-identity";
import { PagingCoverageCell } from "@/components/notifications/member-coverage";
import {
  downloadMonitoringCoverageCsv,
  useMembers,
  useMonitoringCoverage,
  type CoverageDisabledCheck,
  type CoveragePolicy,
} from "@/api/hooks";
import type { EvidencePackRange } from "@/lib/evidence-pack";
import { formatDurationSeconds } from "@/lib/availability-rows";
import {
  coverageLists,
  gapKey,
  isAllClear,
  reasonKey,
  ROW_LIMIT,
  visibleRows,
} from "@/lib/monitoring-coverage";

interface Props {
  org: string;
  range: EvidencePackRange;
  valid: boolean;
  timezone: string;
}

export function MonitoringCoverageCard({ org, range, valid, timezone }: Props) {
  const { t } = useTranslation("org");
  const { data: report, isLoading, error } = useMonitoringCoverage(org, range, timezone, valid);
  const [downloading, setDownloading] = useState(false);

  const download = async () => {
    setDownloading(true);
    try {
      await downloadMonitoringCoverageCsv(org, range, timezone);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t("compliance.downloadFailed"));
    } finally {
      setDownloading(false);
    }
  };

  return (
    <Card data-testid="coverage-card">
      <CardHeader className="gap-3 space-y-0 sm:flex-row sm:items-start sm:justify-between">
        <div className="space-y-1.5">
          <CardTitle className="flex items-center gap-2">
            <ShieldCheck className="h-5 w-5" />
            {t("compliance.coverage.title")}
          </CardTitle>
          <CardDescription>{t("compliance.coverage.subtitle")}</CardDescription>
        </div>
        <Button
          variant="outline"
          onClick={() => void download()}
          disabled={!valid || downloading}
          className="w-full shrink-0 sm:w-auto"
          data-testid="coverage-download-csv"
        >
          {downloading ? (
            <Loader2 className="mr-1 h-4 w-4 animate-spin" />
          ) : (
            <Download className="mr-1 h-4 w-4" />
          )}
          {t("compliance.coverage.downloadCsv")}
        </Button>
      </CardHeader>
      <CardContent className="space-y-4">
        {isLoading || (!report && !error && valid) ? (
          <div
            className="grid grid-cols-2 gap-3 lg:grid-cols-4"
            data-testid="coverage-loading"
          >
            {[0, 1, 2, 3].map((index) => (
              <Skeleton key={index} className="h-28 w-full rounded-xl" />
            ))}
          </div>
        ) : error ? (
          <Alert variant="destructive" data-testid="coverage-error">
            <AlertCircle className="h-4 w-4" />
            <AlertDescription>
              {error instanceof Error && error.message
                ? error.message
                : t("compliance.coverage.loadFailed")}
            </AlertDescription>
          </Alert>
        ) : report ? (
          <CoverageReportView org={org} report={report} />
        ) : null}
      </CardContent>
    </Card>
  );
}

function CoverageReportView({
  org,
  report,
}: {
  org: string;
  report: NonNullable<ReturnType<typeof useMonitoringCoverage>["data"]>;
}) {
  const { t } = useTranslation("org");
  const { summary } = report;
  const lists = useMemo(() => coverageLists(report), [report]);
  const { data: membersData } = useMembers(org);
  // The report names users; the member pages are keyed by membership.
  const membershipOf = useMemo(
    () => new Map((membersData?.data ?? []).map((member) => [member.userUid, member.uid])),
    [membersData],
  );

  const tiles = [
    {
      key: "unrouted",
      count: summary.checksUnrouted,
      sub: t("compliance.coverage.tiles.unroutedSub", { total: summary.checks }),
      icon: <BellOff />,
      tone: "error" as const,
    },
    {
      key: "policies",
      count: summary.policiesWithGaps,
      sub: t("compliance.coverage.tiles.policiesSub", { total: summary.policies }),
      icon: <ShieldAlert />,
      tone: "warning" as const,
    },
    {
      key: "members",
      count: summary.membersUnreached,
      sub: t("compliance.coverage.tiles.membersSub", { total: summary.members }),
      icon: <UserX />,
      tone: "warning" as const,
    },
    {
      key: "disabled",
      count: summary.checksDisabledInPeriod,
      sub: t("compliance.coverage.tiles.disabledSub", {
        duration: formatDurationSeconds(summary.disabledSecondsTotal),
      }),
      icon: <PowerOff />,
      tone: "warning" as const,
    },
  ];

  return (
    <div className="space-y-4">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4" data-testid="coverage-tiles">
        {tiles.map((tile) => (
          <div
            key={tile.key}
            data-testid={`coverage-tile-${tile.key}`}
            data-count={tile.count}
            data-state={tile.count === 0 ? "ok" : "finding"}
            className="min-w-0"
          >
            <KpiTile
              label={t(`compliance.coverage.tiles.${tile.key}`)}
              value={tile.count}
              icon={tile.icon}
              sub={tile.sub}
              tone={tile.count === 0 ? "ok" : tile.tone}
            />
          </div>
        ))}
      </div>

      {isAllClear(report) && (
        <p className="text-sm text-muted-foreground" data-testid="coverage-all-clear">
          {t("compliance.coverage.allClear")}
        </p>
      )}

      {summary.policies === 0 && summary.checks > 0 && (
        <Alert data-testid="coverage-no-policy">
          <AlertCircle className="h-4 w-4" />
          <AlertTitle>{t("compliance.coverage.noPolicy.title")}</AlertTitle>
          <AlertDescription>
            {t("compliance.coverage.noPolicy.body")}{" "}
            <Link
              to="/orgs/$org/escalation-policies/new"
              params={{ org }}
              className="underline"
              data-testid="coverage-no-policy-link"
            >
              {t("compliance.coverage.noPolicy.link")}
            </Link>
          </AlertDescription>
        </Alert>
      )}

      <FindingList
        id="unrouted"
        title={t("compliance.coverage.lists.unrouted")}
        count={lists.unrouted.length}
        rows={lists.unrouted}
        render={(check) => (
          <Row key={check.checkUid} testId={`coverage-unrouted-row-${check.checkUid}`}>
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <CheckLink org={org} uid={check.checkUid} name={check.name} />
              <CheckTypeBadge type={check.type} />
            </div>
            <span className="text-sm text-muted-foreground">
              {t(`compliance.coverage.${reasonKey(check)}`, { policy: check.policyName ?? "" })}
            </span>
          </Row>
        )}
      >
        {lists.channelOnly.length > 0 && (
          <div className="space-y-2 pt-2" data-testid="coverage-channel-only">
            <div className="text-sm font-medium">{t("compliance.coverage.lists.channelOnly")}</div>
            <p className="text-xs text-muted-foreground">
              {t("compliance.coverage.lists.channelOnlyHelp")}
            </p>
            <RowList
              rows={lists.channelOnly}
              render={(check) => (
                <Row key={check.checkUid} testId={`coverage-channel-only-row-${check.checkUid}`}>
                  <div className="flex min-w-0 flex-wrap items-center gap-2">
                    <CheckLink org={org} uid={check.checkUid} name={check.name} />
                    <CheckTypeBadge type={check.type} />
                  </div>
                  <span className="text-sm text-muted-foreground">
                    {check.channels.length > 0
                      ? t("compliance.coverage.channels", { channels: check.channels.join(", ") })
                      : t(`compliance.coverage.${reasonKey(check)}`, {
                          policy: check.policyName ?? "",
                        })}
                  </span>
                </Row>
              )}
            />
          </div>
        )}
      </FindingList>

      <FindingList
        id="policies"
        title={t("compliance.coverage.lists.policies")}
        count={summary.policiesWithGaps}
        rows={[...lists.policies, ...lists.unusedPolicies]}
        render={(policy) => <PolicyRow key={policy.policyUid} org={org} policy={policy} />}
      />

      <FindingList
        id="members"
        title={t("compliance.coverage.lists.members")}
        count={lists.members.length}
        rows={lists.members}
        render={(member) => {
          const membership = membershipOf.get(member.userUid);
          const label = member.name || member.email;
          return (
            <Row key={member.userUid} testId={`coverage-member-row-${member.userUid}`}>
              <div className="min-w-0 space-y-0.5">
                {membership ? (
                  <Link
                    to="/orgs/$org/organization/members/$memberUid/paging"
                    params={{ org, memberUid: membership }}
                    className="font-medium hover:underline"
                    data-testid="coverage-member-link"
                  >
                    {label}
                  </Link>
                ) : (
                  <span className="font-medium">{label}</span>
                )}
                <div className="break-all text-xs text-muted-foreground">
                  {member.email} · {t(`members.role.${member.role}`)}
                </div>
              </div>
              <PagingCoverageCell coverage={member} />
            </Row>
          );
        }}
      />

      <FindingList
        id="disabled"
        title={t("compliance.coverage.lists.disabled")}
        count={lists.disabled.length}
        rows={lists.disabled}
        render={(check) => <DisabledRow key={check.checkUid} org={org} check={check} />}
      />
    </div>
  );
}

// One collapsible list: open when it holds findings, its count beside the
// title while collapsed, and the rest of a long list behind "Show all".
function FindingList<T>({
  id,
  title,
  count,
  rows,
  render,
  children,
}: {
  id: string;
  title: string;
  count: number;
  rows: T[];
  render: (row: T) => ReactNode;
  children?: ReactNode;
}) {
  const { t } = useTranslation("org");
  return (
    <div className="rounded-lg border" data-testid={`coverage-list-${id}`} data-count={count}>
      <CollapsibleSection
        title={
          <span className="flex items-center gap-2">
            {title}
            <Badge variant={count > 0 ? "default" : "secondary"}>{count}</Badge>
          </span>
        }
        defaultOpen={count > 0}
        data-testid={`coverage-list-${id}-toggle`}
      >
        {rows.length === 0 && (
          <p className="text-sm text-muted-foreground">{t("compliance.coverage.lists.empty")}</p>
        )}
        {rows.length > 0 && <RowList rows={rows} render={render} />}
        {children}
      </CollapsibleSection>
    </div>
  );
}

function RowList<T>({ rows, render }: { rows: T[]; render: (row: T) => ReactNode }) {
  const { t } = useTranslation("org");
  const [showAll, setShowAll] = useState(false);
  return (
    <div className="space-y-2">
      <ul className="divide-y rounded-md border text-sm">{visibleRows(rows, showAll).map(render)}</ul>
      {!showAll && rows.length > ROW_LIMIT && (
        <Button
          variant="ghost"
          size="sm"
          onClick={() => setShowAll(true)}
          data-testid="coverage-show-all"
        >
          {t("compliance.coverage.showAll", { total: rows.length })}
        </Button>
      )}
    </div>
  );
}

function Row({ testId, children }: { testId: string; children: ReactNode }) {
  return (
    <li
      className="flex min-w-0 flex-col gap-1 px-3 py-2 sm:flex-row sm:items-center sm:justify-between sm:gap-3"
      data-testid={testId}
    >
      {children}
    </li>
  );
}

function CheckLink({ org, uid, name }: { org: string; uid: string; name: string }) {
  return (
    <Link
      to="/orgs/$org/checks/$checkUid"
      params={{ org, checkUid: uid }}
      className="min-w-0 break-all font-medium hover:underline"
      data-testid="coverage-check-link"
    >
      {name}
    </Link>
  );
}

function PolicyRow({ org, policy }: { org: string; policy: CoveragePolicy }) {
  const { t } = useTranslation("org");
  return (
    <li
      className={"space-y-1 px-3 py-2" + (policy.unused ? " opacity-60" : "")}
      data-testid={`coverage-policy-row-${policy.policyUid}`}
      data-unused={policy.unused}
    >
      <div className="flex flex-wrap items-center gap-2">
        <Link
          to="/orgs/$org/escalation-policies/$uid"
          params={{ org, uid: policy.policyUid }}
          className="break-all font-medium hover:underline"
          data-testid="coverage-policy-link"
        >
          {policy.name}
        </Link>
        {policy.unused && (
          <Badge variant="outline" data-testid="coverage-policy-unused">
            {t("compliance.coverage.unused")}
          </Badge>
        )}
      </div>
      {policy.gaps.length > 0 && (
        <ul className="space-y-0.5 text-sm text-muted-foreground">
          {policy.gaps.map((gap, index) => (
            <li key={`${gap.step}-${gap.kind}-${index}`} data-testid="coverage-policy-gap">
              {t(`compliance.coverage.${gapKey(gap)}`, { step: gap.step })}
            </li>
          ))}
        </ul>
      )}
    </li>
  );
}

function DisabledRow({ org, check }: { org: string; check: CoverageDisabledCheck }) {
  const { t } = useTranslation("org");
  const when = (value: string) => new Date(value).toLocaleString();
  return (
    <li className="space-y-1 px-3 py-2" data-testid={`coverage-disabled-row-${check.checkUid}`}>
      <div className="flex flex-wrap items-center gap-2">
        <CheckLink org={org} uid={check.checkUid} name={check.name} />
        <span className="text-sm tabular-nums text-muted-foreground">
          {t("compliance.coverage.timeOff", {
            duration: formatDurationSeconds(check.disabledSeconds),
          })}
        </span>
        {check.currentlyDisabled && (
          <Badge variant="destructive" data-testid="coverage-still-disabled">
            {t("compliance.coverage.stillDisabled")}
          </Badge>
        )}
      </div>
      <ul className="space-y-0.5 text-xs text-muted-foreground">
        {check.intervals.map((interval, index) => (
          <li key={`${interval.from}-${index}`} data-testid="coverage-disabled-interval">
            {when(interval.from)} → {interval.to ? when(interval.to) : t("compliance.coverage.untilEnd")}
            {" · "}
            {interval.startedBeforePeriod
              ? t("compliance.coverage.disabledBeforePeriod")
              : t("compliance.coverage.disabledBy", { actor: interval.disabledBy })}
            {interval.to && (
              <>
                {" · "}
                {t("compliance.coverage.enabledBy", { actor: interval.enabledBy })}
              </>
            )}
          </li>
        ))}
      </ul>
      {check.historyTruncated && (
        <p className="text-xs italic text-muted-foreground" data-testid="coverage-history-truncated">
          {t("compliance.coverage.historyTruncated", {
            date: check.historyStartsAt
              ? new Date(check.historyStartsAt).toLocaleDateString()
              : "—",
          })}
        </p>
      )}
    </li>
  );
}
