// Counters on this page come from GET /orgs/{org}/checks/stats (useCheckStatsCounts),
// never from the checks list: the list endpoint clamps a page to 100 rows, so
// counting `checksQuery.data` was silently wrong for every org with more checks
// than that (GitHub issue #172). The checks query below is still issued, but
// only to render the rows of the "Checks" card — never to derive a number.
// The availability percentages ride their own `?with=availability` request
// (useCheckStatsAvailability): they fold 30 days of results and take seconds on
// a cold server cache, so the counters render first and the availability tile
// fills in when it lands (fclairamb/solidping-business#140).
import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useNavigate } from "@tanstack/react-router";
import {
  Activity,
  AlertTriangle,
  ArrowRight,
  CheckCircle,
  Clock,
  Globe,
  Layers,
  LayoutDashboard,
  ListChecks,
  Loader2,
  RefreshCw,
  SearchX,
  TrendingUp,
  X,
} from "lucide-react";
import {
  useCheckGroups,
  useCheckStatsAvailability,
  useCheckStatsCounts,
  useRecentFailures,
  useIncidents,
  useOpenPublications,
  useInfiniteChecks,
  useOrgAvailabilityBucketsPages,
  type Check,
  type CheckStatsAvailability,
  type CheckStatsCounts,
  type CheckStatsFilter,
  type IncidentDetail,
  type OpenPublication,
  type OrgAvailabilityBucketsResponse,
} from "@/api/hooks";
import {
  effectiveStatus,
  flattenCheckPages,
  GLANCE_PAGE_SIZE,
  isAttentionStatus,
} from "@/components/dashboard/glance-order";
import { glanceCellZoom, glanceStripWindow } from "@/components/dashboard/glance-strip-window";
import {
  AVAILABILITY_TIER_STYLE,
  availabilityTier,
} from "@/lib/availability-tier";
import {
  groupHeaderCounts,
  groupIncidentsByCheckGroup,
  type IncidentGroupRow,
} from "@/lib/incident-grouping";
import { formatIssuesSubtitle } from "@/lib/issues-banner";
import { useAuth } from "@/contexts/AuthContext";
import {
  DASHBOARD_WINDOWS,
  dashboardWindowOrDefault,
  type DashboardWindow,
} from "@/lib/preferences-sync";
import { SegmentedControl } from "@/components/ui/segmented-control";
import {
  CHECKS_LIST_POLL_MS,
  stretchWhileLive,
  useLiveSubscription,
  useScopeLive,
} from "@/contexts/LiveEventsContext";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { UptimeStrip, type UptimeBucket } from "@/components/ui/uptime-strip";
import { MyOnCallWidget } from "@/components/dashboard/my-on-call";
import { RecentFailuresCard } from "@/components/dashboard/recent-failures-card";
import { PublicOnlyIssueRow } from "@/components/dashboard/public-only-issue-row";
import { SectionError } from "@/components/dashboard/section-error";
import { ChecksFilterBar } from "@/components/checks/checks-filter-bar";
import {
  checksFiltersLinkSearch,
  useChecksFilters,
  type ChecksFiltersSearch,
} from "@/components/checks/use-checks-filters";
import { EmptyStateOnboarding } from "@/components/dashboard/empty-state-onboarding";
import { OnboardingChecklist } from "@/components/dashboard/onboarding-checklist";
import { GitHubStarPrompt } from "@/components/dashboard/github-star-prompt";
import { DashboardSamplesLine } from "@/components/dashboard/samples-line";
import { AcquisitionPrompt } from "@/components/dashboard/acquisition-prompt";
import { KpiTile } from "@/components/shared/kpi-tile";
import { PageHeader } from "@/components/shared/page-header";
import { statusStyle } from "@/lib/status-style";
import { StatusBadge } from "@/components/shared/status-badge";
import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";
import { localizeGenerated } from "@/lib/localized-text";
import { publicationsByIncident, publicOnlyIssues } from "@/lib/current-issues";
import { publicationStateLabel } from "@/lib/publication-labels";

const CHECK_POLL_MS = 30_000;
const INCIDENT_POLL_MS = 30_000;
const RESULT_POLL_MS = 60_000;

// Neutral snapshot used while the stats query is pending or has failed. Never
// a source of truth — just keeps the tiles from rendering `undefined`.
const EMPTY_CHECK_STATS: CheckStatsCounts = {
  total: 0,
  enabled: 0,
  disabled: 0,
  byStatus: {},
  down: 0,
  hardDown: 0,
  oldestEnabledCheckCreatedAt: null,
  samples: 0,
};
// The stats field holding the availability over `period`.
function availabilityForWindow(
  stats: CheckStatsAvailability | undefined,
  period: DashboardWindow,
): number | null {
  switch (period) {
    case "7d":
      return stats?.availability7d ?? null;
    case "30d":
      return stats?.availability30d ?? null;
    default:
      return stats?.availability24h ?? null;
  }
}

// The i18next context of a window's strings: the 24h ones are the base keys,
// the others carry a `_7d` / `_30d` suffix.
function windowContext(period: DashboardWindow): string | undefined {
  return period === "24h" ? undefined : period;
}

interface OrgDashboardPageProps {
  org: string;
  /**
   * The filter bar's URL params (q, status, type, labels, group; spec
   * 2026-12-18-12): they scope the checks list, the banner and the tiles.
   */
  filtersSearch?: ChecksFiltersSearch;
  /** Writes a patch over the filter params. */
  onFiltersChange?: (patch: ChecksFiltersSearch) => void;
}

const NO_FILTERS: ChecksFiltersSearch = {};
const ignoreFiltersChange = () => {};

function formatRelative(date: Date, now: number): string {
  const diffSec = Math.max(0, Math.floor((now - date.getTime()) / 1000));
  if (diffSec < 60) return `${diffSec}s`;
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return `${diffMin}m`;
  const diffHour = Math.floor(diffMin / 60);
  if (diffHour < 24) return `${diffHour}h`;
  return `${Math.floor(diffHour / 24)}d`;
}

function useTick(intervalMs: number) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), intervalMs);
    return () => clearInterval(id);
  }, [intervalMs]);
  return now;
}

interface CheckUptime {
  buckets: UptimeBucket[];
  latestDurationMs?: number;
}

// Maps the server's bucketed availability (one DTO per check, oldest → newest)
// onto the strip's cells, plus the most recent cell's latency.
function bucketsToUptime(
  data: OrgAvailabilityBucketsResponse["data"] | undefined,
): Record<string, CheckUptime> {
  const out: Record<string, CheckUptime> = {};
  for (const [checkUid, entry] of Object.entries(data ?? {})) {
    out[checkUid] = {
      buckets: entry.buckets.map((b) => ({
        periodStart: b.periodStart,
        availabilityPct: b.availabilityPct ?? undefined,
        durationMs: b.avgDurationMs,
        // Carried so the strip can apply the shared small-bucket guard (one failed
        // sample is never red) instead of classifying on the percentage alone.
        totalChecks: b.totalChecks,
        successfulChecks: b.successfulChecks,
        status: b.status,
      })),
      latestDurationMs: entry.latestDurationMs,
    };
  }
  return out;
}

export function OrgDashboardPage({
  org,
  filtersSearch = NO_FILTERS,
  onFiltersChange = ignoreFiltersChange,
}: OrgDashboardPageProps) {
  const { t } = useTranslation("dashboard");
  const { t: tNav } = useTranslation("nav");
  const { organizations, user, updatePreferences } = useAuth();
  // The window of the availability tile and banner: the user's saved choice
  // (users.preferences.dashboardWindow, spec 2026-11-09-02), 24h by default.
  const availabilityWindow = dashboardWindowOrDefault(user?.preferences?.dashboardWindow);
  const changeAvailabilityWindow = (next: DashboardWindow) => {
    // Best effort: the choice applies at once, a failed save only means the
    // next page load starts from the previous one.
    updatePreferences({ dashboardWindow: next }).catch(() => {});
  };
  // Assume the checklist is up until it says otherwise, so the star prompt
  // never flashes in before the checklist has decided.
  const [onboardingVisible, setOnboardingVisible] = useState(true);
  // Same for the acquisition prompt: the two one-time asks never stack.
  const [acquisitionVisible, setAcquisitionVisible] = useState(false);
  const orgName = organizations.find((o) => o.slug === org)?.name || org;
  // Collection subscriptions: the dashboard shows org-wide check membership,
  // status/results (via the `checks` scope), incidents, and the activity
  // feed. Each scope's own subscribed ack gates its poll stretch — a
  // rejected/unacked scope keeps polling at its base rate.
  useLiveSubscription({ entity: "checks" });
  useLiveSubscription({ entity: "incidents" });
  const checksLive = useScopeLive({ entity: "checks" });
  const incidentsLive = useScopeLive({ entity: "incidents" });

  // The filter bar (spec 2026-12-18-12): the same bar and URL params as the
  // checks page. It scopes the checks list, the banner and the tiles; the
  // active incidents stay org-wide and say so.
  const { data: checkGroups, isLoading: checkGroupsLoading } = useCheckGroups(org);
  const filters = useChecksFilters({
    search: filtersSearch,
    update: onFiltersChange,
    groups: checkGroups,
    groupsLoading: checkGroupsLoading,
  });
  // A group slug resolves to a uid once the groups have loaded: until then
  // every filtered query waits, so it never answers for the whole org.
  const filterReady = !filters.groupFilterPending;
  const statsFilter: CheckStatsFilter | undefined = filters.isFiltering
    ? {
        q: filters.debouncedQuery || undefined,
        status: filters.statusParam,
        type: filters.typeParam,
        checkGroupUid: filters.groupFilterUid,
        labels: filters.labelsParam,
      }
    : undefined;
  // The tiles' links to the checks page carry the active filter.
  const checksLinkSearch = checksFiltersLinkSearch(filtersSearch, filters.debouncedQuery);

  // Rows of the checks card: every check of the org matching the filter, in
  // the server's sort=attention order (failing checks first, over the whole
  // org: spec 2026-12-18-10), loaded a page at a time as the user scrolls. No
  // counter is derived from this query — see statsQuery below.
  const checksQuery = useInfiniteChecks(
    org,
    {
      with: "last_result,last_status_change",
      sort: "attention",
      limit: GLANCE_PAGE_SIZE,
      ...statsFilter,
    },
    { enabled: filterReady },
  );
  // The org's own counters, whatever the filter: they decide between the
  // dashboard and the empty-org onboarding, and feed the one-time prompts.
  const orgStatsQuery = useCheckStatsCounts(org, {
    refetchInterval: stretchWhileLive(CHECK_POLL_MS, checksLive),
  });
  // The counters of the filtered checks, only while a filter is active.
  const scopedStatsQuery = useCheckStatsCounts(org, {
    refetchInterval: stretchWhileLive(CHECK_POLL_MS, checksLive),
    filter: statsFilter,
    enabled: !!statsFilter && filterReady,
  });
  // Every KPI counter on this page. Server-side aggregate, so it is correct
  // regardless of how many checks the org has.
  const statsQuery = statsFilter ? scopedStatsQuery : orgStatsQuery;
  // The availability KPI: a separate, slower request that never gates the
  // page (fclairamb/solidping-business#140), for the filtered checks.
  const availabilityQuery = useCheckStatsAvailability(org, {
    refetchInterval: stretchWhileLive(CHECK_POLL_MS, checksLive),
    filter: statsFilter,
    enabled: filterReady,
  });
  // One row per check with a failed run lately (spec 2026-12-24-01), following
  // the same filters as the checks card. Not refetched on each result hint: a
  // poll bounds its staleness, status transitions invalidate it.
  const recentFailuresQuery = useRecentFailures(org, {
    refetchInterval: stretchWhileLive(RESULT_POLL_MS, checksLive),
    filter: statsFilter,
    enabled: filterReady,
  });
  const incidentsQuery = useIncidents(org, {
    state: "active",
    size: 5,
    with: "check",
    hideSuppressed: true,
    refetchInterval: stretchWhileLive(INCIDENT_POLL_MS, incidentsLive),
  });
  // What the public pages still announce: the state of the incidents above,
  // and the entries no active incident stands for.
  const openPublications = useOpenPublications(org, {
    refetchInterval: stretchWhileLive(INCIDENT_POLL_MS, incidentsLive),
  });
  const publicOnly = publicOnlyIssues(openPublications);

  // Manual polling for checks: a tick + refetch(), which reloads the loaded
  // pages in order. Deliberately NOT stretched while live: a `results`
  // hint no longer invalidates the checks-list roots (spec 2026-08-09-07), so
  // this tick is what keeps the glance card's per-run cells fresh between
  // status transitions — see CHECKS_LIST_POLL_MS.
  const checkTick = useTick(CHECKS_LIST_POLL_MS);
  useEffect(() => {
    if (checkTick) checksQuery.refetch();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [checkTick]);

  const { checks, uidPages } = useMemo(
    () => flattenCheckPages(checksQuery.data?.pages),
    [checksQuery.data],
  );
  const incidents = incidentsQuery.data?.data || [];

  // The glance strips ride their OWN requests, one per page of checks (the
  // endpoint takes at most 100 UIDs, and a new page must not refetch the
  // strips of the previous ones), enabled once the checks list has landed, so
  // they never sit on the page's critical path. Server-side bucketed
  // availability: hour rows only exist once raw rows age past retention_raw, so
  // the trailing day lives in raw rows the browser must never pull fleet-wide.
  // The strips follow the dashboard window (24h: hourly cells, 7d: 6-hour
  // cells, 30d: daily cells), ending with the current cell, so the server
  // returns exactly that many aligned cells.
  const tickNow = useTick(1000);
  // Recomputed once per hour (every width is a whole number of hours), not on
  // each 1s tick, so the query key stays stable within a cell.
  const hourStart = Math.floor(tickNow / 3_600_000) * 3_600_000;
  const stripWindow = useMemo(
    () => glanceStripWindow(availabilityWindow, hourStart),
    [availabilityWindow, hourStart],
  );
  const hourlyResultsQuery = useOrgAvailabilityBucketsPages(
    org,
    uidPages,
    stripWindow,
    {
      enabled: checksQuery.isSuccess,
      refetchInterval: stretchWhileLive(RESULT_POLL_MS, checksLive),
    },
  );

  // Only the KPIs gate the page: they also decide between the dashboard and
  // the empty-org onboarding. Every other section renders as soon as its own
  // query lands, with its own skeleton meanwhile, so the slowest request (the
  // checks list, the events feed) never holds back the counters
  // (fclairamb/solidping-business#131).
  const isInitialLoading = orgStatsQuery.isPending;

  // Every counter below reads the server-side aggregate. `stats` falls back to
  // an all-zero snapshot only while the query is pending or has errored — the
  // page renders skeletons in the pending case, and a failed stats query is
  // better shown as zeros than as a wrong page-derived number.
  const orgStats: CheckStatsCounts = orgStatsQuery.data ?? EMPTY_CHECK_STATS;
  const stats: CheckStatsCounts = statsQuery.data ?? EMPTY_CHECK_STATS;

  // The onboarding reads the unfiltered total: a filter that matches nothing
  // gets its own empty state, never the onboarding.
  const isEmptyOrg = !orgStatsQuery.isPending && orgStats.total === 0;
  const filteredLoading = !!statsFilter && !filters.groupFilterUnknown && (!filterReady || statsQuery.isPending);
  const noMatch =
    filters.groupFilterUnknown ||
    (!!statsFilter && !filteredLoading && !statsQuery.isPlaceholderData && stats.total === 0);

  const enabledCount = stats.enabled;
  const disabledCount = stats.disabled;
  const downCount = stats.down;
  const hardDownCount = stats.hardDown;
  const totalChecksCount = stats.total;
  const timeoutOnlyCount = downCount - hardDownCount;
  // The tile and banner need the true count of active incidents, not the
  // page length — the query below caps at `size: 5` for the "needs
  // attention" list, so `incidents.length` alone silently truncates at 5.
  const incidentsCount = incidentsQuery.data?.total ?? incidents.length;
  // Server-computed (specs 2026-08-26-09, 2026-11-09-02): one field per
  // window, all in the same availability response, so switching is instant.
  // Pending, it is not "no data": the tile and the banner show a skeleton.
  const availabilityPending = availabilityQuery.isPending;
  const availabilityPct = availabilityForWindow(
    availabilityQuery.data,
    availabilityWindow,
  );
  const availabilityTierValue = availabilityTier(availabilityPct);

  const uptimeByCheck = useMemo(
    () => bucketsToUptime(hourlyResultsQuery.data),
    [hourlyResultsQuery.data],
  );

  const refreshAll = () => {
    checksQuery.refetch();
    orgStatsQuery.refetch();
    if (statsFilter) scopedStatsQuery.refetch();
    availabilityQuery.refetch();
    incidentsQuery.refetch();
    hourlyResultsQuery.refetch();
    recentFailuresQuery.refetch();
  };

  const isRefetching =
    checksQuery.isRefetching ||
    orgStatsQuery.isRefetching ||
    statsQuery.isRefetching ||
    availabilityQuery.isRefetching ||
    incidentsQuery.isRefetching ||
    hourlyResultsQuery.isRefetching ||
    recentFailuresQuery.isRefetching;

  const latestUpdate = Math.max(
    checksQuery.dataUpdatedAt || 0,
    orgStatsQuery.dataUpdatedAt || 0,
    statsQuery.dataUpdatedAt || 0,
    availabilityQuery.dataUpdatedAt || 0,
    incidentsQuery.dataUpdatedAt || 0,
    hourlyResultsQuery.dataUpdatedAt || 0,
    recentFailuresQuery.dataUpdatedAt || 0,
  );
  const updatedLabel =
    latestUpdate > 0
      ? tickNow - latestUpdate < 5_000
        ? t("justUpdated")
        : t("updatedAgo", {
            time: formatRelative(new Date(latestUpdate), tickNow),
          })
      : "";

  return (
    <div className="space-y-6">
      <PageHeader
        icon={LayoutDashboard}
        title={tNav("dashboard")}
        description={
          <>
            <span className="font-medium text-foreground">{orgName}</span>
            {statsFilter ? (
              // A screenshot of a filtered page must not read as the whole
              // organization.
              <Badge variant="secondary" className="ml-2 align-middle" data-testid="dashboard-filtered-badge">
                {t("filters.badge")}
              </Badge>
            ) : null}
            {" — "}
            {t("subtitle")}
          </>
        }
        actions={
          <div className="flex flex-wrap items-center gap-3 text-sm text-muted-foreground">
            {updatedLabel ? <span>{updatedLabel}</span> : null}
            <SegmentedControl<DashboardWindow>
              value={availabilityWindow}
              onValueChange={changeAvailabilityWindow}
              aria-label={t("window.label")}
              options={DASHBOARD_WINDOWS.map((value) => ({
                value,
                label: t(`window.${value}`),
                testId: `dashboard-window-${value}`,
              }))}
            />
            <Button
              variant="outline"
              size="icon"
              onClick={refreshAll}
              disabled={isRefetching}
              aria-label={t("refresh")}
            >
              <RefreshCw
                className={`h-4 w-4 ${isRefetching ? "animate-spin" : ""}`}
              />
            </Button>
          </div>
        }
        className="flex-wrap"
      />

      {!isInitialLoading && !isEmptyOrg ? (
        // Under the header and its window selector, above everything it
        // scopes (spec 2026-12-18-12).
        <ChecksFilterBar org={org} filters={filters} testId="dashboard-filter-bar" />
      ) : null}

      {isInitialLoading ? (
        <DashboardSkeleton />
      ) : isEmptyOrg ? (
        <EmptyStateOnboarding org={org} />
      ) : filteredLoading ? (
        <DashboardSkeleton />
      ) : (
        <>
          {noMatch ? (
            // The filter matches no check (GitHub issue #1614): the no-match
            // card stands where the banner would, and every widget below
            // stays mounted on its own zero state for the empty filtered
            // set — tiles read 0, the checks card lists nothing.
            <DashboardNoMatch onReset={filters.resetFacets} onClearSearch={() => filters.setText("")} />
          ) : incidentsQuery.isPending ? (
            <Skeleton
              data-testid="dashboard-banner-skeleton"
              className="h-12 rounded-xl"
            />
          ) : (
            <OverallStatusBanner
              org={org}
              allGreen={downCount === 0 && incidentsCount === 0}
              hardDownCount={hardDownCount}
              timeoutOnlyCount={timeoutOnlyCount}
              incidentsCount={incidentsCount}
              // Same figure as the "Monitored checks" tile: disabled checks
              // are not monitored (fclairamb/solidping-business#182).
              checksCount={enabledCount}
              availabilityPct={availabilityPct}
              availabilityPending={availabilityPending}
              availabilityWindow={availabilityWindow}
              checksLinkSearch={checksLinkSearch}
            />
          )}

          {/* Two columns on a phone: four full-width tiles pushed everything
              else three screens down. */}
          <div className="grid grid-cols-2 gap-3 sm:gap-4 lg:grid-cols-4">
            <Link
              to="/orgs/$org/checks"
              params={{ org }}
              search={checksLinkSearch}
              className="block"
              data-testid="kpi-tile-monitored"
            >
              <KpiTile
                label={t("kpi.monitored")}
                value={enabledCount}
                icon={<ListChecks />}
                tone="primary"
                sub={
                  disabledCount > 0
                    ? t("kpi.monitoredDisabled", { count: disabledCount })
                    : t("kpi.totalEndpoints", { count: totalChecksCount })
                }
              />
            </Link>
            {/* Under a no-match filter the tile shows its zero state instead
                of a skeleton: an unresolvable ?group= slug leaves this query
                disabled (it never lands), and a resolved zero-match filter
                lands with no availability anyway. */}
            {availabilityPending && !noMatch ? (
              <Skeleton
                data-testid="kpi-tile-availability-skeleton"
                className="h-28 rounded-xl"
              />
            ) : (
              <Link
                to="/orgs/$org/incidents"
                params={{ org }}
                search={{
                  state: "all" as const,
                  showSuppressed: undefined,
                  checkUid: undefined,
                }}
                className="block"
                data-testid="kpi-tile-availability"
              >
                <KpiTile
                  label={t("kpi.availability", { context: windowContext(availabilityWindow) })}
                  value={
                    availabilityPct === null
                      ? "—"
                      : `${availabilityPct.toFixed(2)}%`
                  }
                  valueClassName={AVAILABILITY_TIER_STYLE[availabilityTierValue].value}
                  icon={<TrendingUp />}
                  tone={AVAILABILITY_TIER_STYLE[availabilityTierValue].tone}
                  badge={
                    <Badge
                      variant={AVAILABILITY_TIER_STYLE[availabilityTierValue].badge}
                      data-testid="kpi-availability-badge"
                      data-tier={availabilityTierValue}
                      className="shrink-0"
                    >
                      {t(`kpi.availabilityBadge.${availabilityTierValue}`)}
                    </Badge>
                  }
                  sub={
                    availabilityPct === null
                      ? t("kpi.availabilityNoDataSub")
                      : t("kpi.availabilitySub", {
                          context: windowContext(availabilityWindow),
                        })
                  }
                />
              </Link>
            )}
            <Link
              to="/orgs/$org/checks"
              params={{ org }}
              search={{ ...checksLinkSearch, status: "down" }}
              className="block"
              data-testid="kpi-tile-down"
            >
              <KpiTile
                label={t("kpi.down")}
                value={downCount}
                icon={<AlertTriangle />}
                tone={downCount > 0 ? "error" : "neutral"}
                valueClassName={downCount > 0 ? "text-status-error-foreground" : undefined}
                sub={downCount > 0 ? t("kpi.badgeNeedsAction") : t("kpi.downSubNone")}
              />
            </Link>
            <Link
              to="/orgs/$org/incidents"
              params={{ org }}
              search={{
                state: "active" as const,
                showSuppressed: undefined,
                checkUid: undefined,
              }}
              className="block"
              data-testid="kpi-tile-incidents"
            >
              <KpiTile
                label={t("kpi.incidents")}
                value={incidentsQuery.isPending ? "—" : incidentsCount}
                icon={<Activity />}
                tone={incidentsCount > 0 ? "warning" : "neutral"}
                valueClassName={
                  incidentsCount > 0 ? "text-status-warning-foreground" : undefined
                }
                sub={
                  // The incidents do not follow the filter yet: say so.
                  statsFilter
                    ? t("filters.allChecks")
                    : !incidentsQuery.isPending && incidentsCount === 0
                      ? t("kpi.incidentsSubNone")
                      : undefined
                }
              />
            </Link>
          </div>

          {/* First-boot samples (spec 2026-12-16-22): one line, no button. */}
          <DashboardSamplesLine org={org} count={orgStats.samples ?? 0} />

          {/* Below the live status: the checklist is a one-time setup aid and
              must not push what is broken right now off the first screen. */}
          {/* The one-time acquisition question is a single row: above the
              checklist, so a long checklist does not push it out of sight. */}
          <AcquisitionPrompt
            totalChecks={orgStats.total}
            onVisibleChange={setAcquisitionVisible}
          />
          <OnboardingChecklist
            org={org}
            samples={orgStats.samples ?? 0}
            onVisibleChange={setOnboardingVisible}
          />
          <GitHubStarPrompt
            stats={orgStats}
            onboardingVisible={onboardingVisible || acquisitionVisible}
          />

          {incidentsCount > 0 || publicOnly.length > 0 ? (
            <CurrentIssuesCard
              org={org}
              incidents={incidents}
              openPublications={openPublications}
              publicOnly={publicOnly}
              checks={checks}
              isError={!!incidentsQuery.error}
              onRetry={() => incidentsQuery.refetch()}
              tickNow={tickNow}
              orgWide={!!statsFilter}
            />
          ) : null}

          <MyOnCallWidget org={org} />

          {/* Under a filter that matches no check, the no-match card already
              says it. */}
          {noMatch ? null : (
            <RecentFailuresCard
              org={org}
              response={recentFailuresQuery.data}
              isError={recentFailuresQuery.isError}
              onRetry={() => recentFailuresQuery.refetch()}
              tickNow={tickNow}
            />
          )}

          {/* Same as the availability tile: under no-match the query is
              disabled and would pend forever — the card's empty row is the
              honest state. */}
          {checksQuery.isPending && !noMatch ? (
            <Skeleton
              data-testid="dashboard-glance-skeleton"
              className="h-96 rounded-xl"
            />
          ) : (
            <ChecksGlanceList
              org={org}
              checks={checks}
              totalCount={totalChecksCount}
              uptimeByCheck={uptimeByCheck}
              bucketSeconds={stripWindow.bucketSeconds}
              stripPeriod={availabilityWindow}
              isError={checksQuery.isError && !checksQuery.isFetchNextPageError}
              onRetry={() => checksQuery.refetch()}
              hasNextPage={checksQuery.hasNextPage}
              isFetchingNextPage={checksQuery.isFetchingNextPage}
              isNextPageError={checksQuery.isFetchNextPageError}
              fetchNextPage={() => checksQuery.fetchNextPage()}
              tickNow={tickNow}
            />
          )}
        </>
      )}
    </div>
  );
}

function DashboardSkeleton() {
  return (
    <div className="space-y-6">
      <Skeleton className="h-12 rounded-xl" />
      <div className="grid grid-cols-2 gap-3 sm:gap-4 lg:grid-cols-4">
        {[...Array(4)].map((_, i) => (
          <Skeleton key={i} className="h-28 rounded-xl" />
        ))}
      </div>
      <Skeleton className="h-96 rounded-xl" />
      <Skeleton className="h-72 rounded-xl" />
    </div>
  );
}

// A filter that matches no check (spec 2026-12-18-12): says so and offers the
// reset, never the empty-org onboarding.
function DashboardNoMatch({ onReset, onClearSearch }: { onReset: () => void; onClearSearch: () => void }) {
  const { t } = useTranslation("dashboard");
  const { t: tChecks } = useTranslation("checks");
  return (
    <Card data-testid="dashboard-no-match">
      <CardContent className="flex flex-col items-center gap-3 py-10 text-center">
        <SearchX className="h-8 w-8 text-muted-foreground" />
        <div className="space-y-1">
          <p className="font-medium">{t("filters.noMatchTitle")}</p>
          <p className="text-sm text-muted-foreground">{t("filters.noMatchDescription")}</p>
        </div>
        <Button
          variant="outline"
          onClick={() => {
            onReset();
            onClearSearch();
          }}
          data-testid="dashboard-no-match-reset"
        >
          {tChecks("resetFilters")}
          <X className="h-4 w-4" />
        </Button>
      </CardContent>
    </Card>
  );
}

interface OverallStatusBannerProps {
  org: string;
  allGreen: boolean;
  hardDownCount: number;
  timeoutOnlyCount: number;
  incidentsCount: number;
  checksCount: number;
  availabilityPct: number | null;
  /** The availability request is still in flight: no figure to show yet. */
  availabilityPending: boolean;
  availabilityWindow: DashboardWindow;
  /** The active filter, carried by the banner's link to the checks page. */
  checksLinkSearch: ChecksFiltersSearch;
}

// Wraps the banner's content in the TanStack Router `<Link>` matching its
// destination — incidents-first, since an active incident carries the
// ack/snooze/resolve workflow while a down check without one is just a
// state. A real `<Link>` (not a `div` + onClick) keeps keyboard focus,
// middle-click and copy-link working. `data-testid="overall-status-banner"`
// lives here so existing E2E assertions keep working unchanged.
function BannerLink({
  org,
  target,
  className,
  checksLinkSearch,
  children,
}: {
  org: string;
  target: "incidents-active" | "checks-down" | "checks-warning";
  className: string;
  checksLinkSearch: ChecksFiltersSearch;
  children: React.ReactNode;
}) {
  if (target === "incidents-active") {
    return (
      <Link
        to="/orgs/$org/incidents"
        params={{ org }}
        search={{
          state: "active" as const,
          showSuppressed: undefined,
          checkUid: undefined,
        }}
        data-testid="overall-status-banner"
        className={className}
      >
        {children}
      </Link>
    );
  }
  return (
    <Link
      to="/orgs/$org/checks"
      params={{ org }}
      search={{ ...checksLinkSearch, status: target === "checks-down" ? "down" : "warning" }}
      data-testid="overall-status-banner"
      className={className}
    >
      {children}
    </Link>
  );
}

function OverallStatusBanner({
  org,
  allGreen,
  hardDownCount,
  timeoutOnlyCount,
  incidentsCount,
  checksCount,
  availabilityPct,
  availabilityPending,
  availabilityWindow,
  checksLinkSearch,
}: OverallStatusBannerProps) {
  const { t } = useTranslation("dashboard");

  if (allGreen) {
    return (
      <div
        data-testid="overall-status-banner"
        className={cn(BANNER_SURFACE, BANNER_TONE.ok)}
      >
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-3">
            <span className="h-2.5 w-2.5 shrink-0 rounded-full bg-status-ok" />
            <div className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
              <h2 className="text-sm font-semibold text-foreground">
                {t("banner.allGreen")}
              </h2>
              <span className="text-xs text-muted-foreground">
                {availabilityPending ? (
                  <Skeleton
                    data-testid="overall-status-banner-availability-skeleton"
                    className="inline-block h-3 w-40 align-middle"
                  />
                ) : availabilityPct === null
                  ? t("banner.allGreenSubNoData", { count: checksCount })
                  : t("banner.allGreenSub", {
                      count: checksCount,
                      availability: availabilityPct.toFixed(2),
                      context: windowContext(availabilityWindow),
                    })}
              </span>
            </div>
          </div>
          {/* The "24h SLA Operational" pill asserts a real SLA figure — with
              no data yet there is nothing honest to claim, so it is
              suppressed rather than shown against a fabricated number. */}
          {availabilityTier(availabilityPct) === "operational" ? (
            <Badge variant="success" className="gap-1.5">
              <CheckCircle className="h-3.5 w-3.5" />
              {t("banner.slaOperational", {
                context: windowContext(availabilityWindow),
              })}
            </Badge>
          ) : null}
        </div>
      </div>
    );
  }

  if (hardDownCount > 0 || incidentsCount > 0) {
    return (
      <BannerLink
        org={org}
        target={incidentsCount > 0 ? "incidents-active" : "checks-down"}
        className="block"
        checksLinkSearch={checksLinkSearch}
      >
        <div className={cn(BANNER_SURFACE, BANNER_LINK, BANNER_TONE.error)}>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex items-center gap-3">
              <span className="relative flex h-2.5 w-2.5 shrink-0">
                <span className="absolute inline-flex h-full w-full rounded-full bg-status-error opacity-60 motion-safe:animate-ping" />
                <span className="relative inline-flex h-2.5 w-2.5 rounded-full bg-status-error" />
              </span>
              <div className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
                <h2 className="text-sm font-semibold text-foreground">
                  {t("banner.issues")}
                </h2>
                <span className="text-xs text-muted-foreground">
                  {formatIssuesSubtitle(t, hardDownCount, incidentsCount)}
                </span>
              </div>
            </div>
            <Badge variant="destructive" className="gap-1.5">
              <AlertTriangle className="h-3.5 w-3.5" />
              {t("banner.activeOutage")}
            </Badge>
          </div>
        </div>
      </BannerLink>
    );
  }

  // Only timeouts (degraded but not hard-down).
  return (
    <BannerLink org={org} target="checks-warning" className="block" checksLinkSearch={checksLinkSearch}>
      <div className={cn(BANNER_SURFACE, BANNER_LINK, BANNER_TONE.warning)}>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-3">
            <span className="h-2.5 w-2.5 shrink-0 rounded-full bg-status-warning" />
            <div className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
              <h2 className="text-sm font-semibold text-foreground">
                {t("banner.warning")}
              </h2>
              <span className="text-xs text-muted-foreground">
                {t("banner.warningSub", { count: timeoutOnlyCount })}
              </span>
            </div>
          </div>
          <Badge variant="warning">{t("banner.degradedPerformance")}</Badge>
        </div>
      </div>
    </BannerLink>
  );
}

// The overall status banner is a card washed with the status color from its
// left edge, fading out by 70% of the width: the state reads at a glance and
// the text sits on the plain card. Same alpha tints in both themes.
const BANNER_SURFACE =
  "rounded-xl border bg-card bg-linear-to-r to-transparent to-70% px-4 py-3 shadow-card";
const BANNER_TONE = {
  ok: "border-status-ok/25 from-status-ok/12",
  error: "border-status-error/30 from-status-error/15",
  warning: "border-status-warning/30 from-status-warning/15",
} as const;
const BANNER_LINK = "cursor-pointer transition-shadow hover:shadow-card-hover";

// Height of one row of the checks card (py-2.5 around a 20px line, plus the
// 1px divider). The rows are laid out with `content-visibility: auto`, so the
// browser skips the layout and paint of the rows outside the viewport and
// reserves this height for them meanwhile: a list of every check of a large
// org stays cheap without windowing the DOM (spec 2026-12-18-10).
const GLANCE_ROW_HEIGHT_PX = 41;

interface ChecksGlanceListProps {
  org: string;
  checks: Check[];
  totalCount: number;
  uptimeByCheck: Record<string, CheckUptime>;
  /** Width of one strip cell, for the cells' tooltip labels. */
  bucketSeconds: number;
  /** Dashboard window the strips follow: a clicked cell opens its chart. */
  stripPeriod: DashboardWindow;
  /** The first page failed: the list shows the section error instead. */
  isError: boolean;
  onRetry: () => void;
  hasNextPage: boolean;
  isFetchingNextPage: boolean;
  /** The last next-page request failed: retry it from the end of the list. */
  isNextPageError: boolean;
  fetchNextPage: () => void;
  tickNow: number;
}

function ChecksGlanceList({
  org,
  checks,
  totalCount,
  uptimeByCheck,
  bucketSeconds,
  stripPeriod,
  isError,
  onRetry,
  hasNextPage,
  isFetchingNextPage,
  isNextPageError,
  fetchNextPage,
  tickNow,
}: ChecksGlanceListProps) {
  const { t } = useTranslation("dashboard");
  const navigate = useNavigate();

  // One sentinel under the last row loads the next page, as on the checks
  // page. The ~two viewports of rootMargin start the request well before the
  // user reaches the end. A failed page is not retried on its own: the user
  // retries it from the error row.
  const sentinelRef = useRef<HTMLDivElement>(null);
  const handleObserver = useCallback(
    (entries: IntersectionObserverEntry[]) => {
      const [entry] = entries;
      if (entry?.isIntersecting && hasNextPage && !isFetchingNextPage && !isNextPageError) {
        fetchNextPage();
      }
    },
    [fetchNextPage, hasNextPage, isFetchingNextPage, isNextPageError],
  );
  useEffect(() => {
    const el = sentinelRef.current;
    if (!el) return;
    const observer = new IntersectionObserver(handleObserver, {
      rootMargin: "1200px 0px",
      threshold: 0,
    });
    observer.observe(el);
    return () => observer.disconnect();
  }, [handleObserver]);

  return (
    <Card data-testid="checks-glance">
      {/* On a phone the title and the link stack. */}
      <CardHeader className="flex flex-col gap-3 space-y-0 py-4 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <CardTitle
            className="flex items-center gap-2 text-base font-semibold"
            data-testid="checks-glance-title"
          >
            {t("glance.title")}
            <Badge variant="secondary" className="font-mono tabular-nums" data-testid="checks-glance-count">
              {totalCount}
            </Badge>
          </CardTitle>
          <CardDescription className="text-xs text-muted-foreground mt-0.5">
            {t("glance.description")}
          </CardDescription>
        </div>
        <Button
          asChild
          variant="ghost"
          size="sm"
          className="shrink-0 self-start whitespace-nowrap text-xs font-medium gap-1 text-primary sm:self-auto"
        >
          <Link to="/orgs/$org/checks" params={{ org }} data-testid="checks-glance-manage">
            {t("glance.manage")} <ArrowRight className="h-3 w-3" />
          </Link>
        </Button>
      </CardHeader>
      <CardContent className="p-0">
        {isError ? (
          <div className="p-6">
            <SectionError onRetry={onRetry} />
          </div>
        ) : checks.length === 0 ? (
          // The filtered set matched no check (GitHub issue #1614): the card
          // stays and says so in a muted row, like the incidents card's own
          // empty state — an empty frame would read as a broken page.
          <div
            data-testid="checks-glance-empty"
            className="flex items-center justify-center gap-2 border-t py-6 text-sm text-muted-foreground"
          >
            <SearchX className="h-5 w-5" />
            <span>{t("filters.noMatchTitle")}</span>
          </div>
        ) : (
          <div className="divide-y border-t">
            {checks.map((check) => {
              const status = effectiveStatus(check);
              const isDisabled = check.enabled === false;
              const needsAttention = isAttentionStatus(status);
              const uptime = uptimeByCheck[check.uid];
              const latencyMs =
                uptime?.latestDurationMs ?? check.lastResult?.durationMs;
              const checkType = check.type || "http";

              return (
                <div
                  key={check.uid}
                  data-testid="glance-row"
                  data-check-name={check.name || check.slug || check.uid}
                  className="group relative"
                  style={{
                    contentVisibility: "auto",
                    containIntrinsicSize: `auto ${GLANCE_ROW_HEIGHT_PX}px`,
                  }}
                >
                  {/* The row is one click target without nesting interactive
                      content: the Link stretches over the whole row via its
                      `after` pseudo-element (positioned against the row's
                      `relative` box — the onboarding-checklist pattern), so
                      the right-side latency/badge stay clickable into the
                      link, while the strip's cells sit ABOVE that overlay
                      (`relative z-10`) and keep their own clicks/tooltips.
                      Wrapping the cells in the link instead would put real
                      <button>s inside an <a> — invalid nested interactive
                      content that axe (nested-interactive) and screen
                      readers both reject. */}
                  {/* A disabled check still reads as paused: the uptime
                     strip desaturates (grayscale on the strip wrapper only),
                     the check name/dot/type/latency step down to muted
                     foreground, and the status badge turns neutral muted —
                     all without opacity dimming, which dragged rendered
                     colors under the 4.5:1 text-contrast bar. The badge is
                     never inside the filtered subtree, so its computed
                     colors match the rendered pixels. */}
                  <div
                    className="flex items-center gap-3 px-4 py-2.5 transition-colors group-hover:bg-muted/50 sm:px-6"
                  >
                  <Link
                    to="/orgs/$org/checks/$checkUid"
                    params={{ org, checkUid: check.uid }}
                    search={{
                      graphPeriod: undefined,
                      graphFull: undefined,
                      region: undefined,
                    }}
                    className="flex min-w-0 flex-1 items-center gap-3 after:absolute after:inset-0 focus-visible:outline-none focus-visible:after:ring-2 focus-visible:after:ring-ring focus-visible:after:ring-offset-2 sm:max-w-[34%]"
                  >
                    {/* One dot carries the status for the eye; the badge on
                        the right carries it in words. */}
                    <span
                      aria-hidden="true"
                      className={`h-2 w-2 shrink-0 rounded-full ${
                        isDisabled ? "bg-muted-foreground/50" : statusStyle(status).color
                      }`}
                    />

                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2">
                        <span
                          data-testid="glance-check-name"
                          className={`truncate text-sm font-medium ${
                            isDisabled ? "text-muted-foreground" : "text-foreground"
                          }`}
                        >
                          {check.name || check.slug || check.uid}
                        </span>
                        <span className="hidden shrink-0 rounded border px-1.5 py-px font-mono text-[10px] uppercase text-muted-foreground md:inline-flex">
                          {checkType}
                        </span>
                      </div>
                    </div>
                  </Link>

                    <div
                      className={`relative z-10 hidden min-w-0 flex-1 items-center px-2 sm:flex ${
                        isDisabled ? "grayscale" : ""
                      }`}
                    >
                      {uptime?.buckets && uptime.buckets.length > 0 ? (
                        <UptimeStrip
                          buckets={uptime.buckets}
                          bucketSeconds={bucketSeconds}
                          className="w-full"
                          onCellClick={(bucket) => {
                            const zoom = glanceCellZoom(
                              stripPeriod,
                              bucket.periodStart,
                              bucketSeconds,
                              Date.now(),
                            );
                            if (!zoom) return;
                            navigate({
                              to: "/orgs/$org/checks/$checkUid",
                              params: { org, checkUid: check.uid },
                              search: { ...zoom, graphFull: undefined, region: undefined },
                            });
                          }}
                        />
                      ) : (
                        // No buckets yet: an empty track, so the column
                        // keeps its shape until the first results land.
                        <div className="h-4 w-full rounded-sm bg-muted/60" />
                      )}
                    </div>

                    <div className="ml-auto flex shrink-0 items-center gap-3 sm:ml-0">
                      {needsAttention && check.lastStatusChange?.time ? (
                        <span className="hidden text-xs text-muted-foreground sm:inline">
                          {t("glance.since", {
                            time: formatRelative(
                              new Date(check.lastStatusChange.time),
                              tickNow,
                            ),
                          })}
                        </span>
                      ) : null}
                      <span className="w-14 text-right font-mono text-xs tabular-nums text-muted-foreground">
                        {latencyMs !== undefined ? `${Math.round(latencyMs)}ms` : "—"}
                      </span>
                      {/* Disabled checks show a neutral (non-green) badge:
                          bg-muted/text-muted-foreground override the status
                          variant's colors in the final tailwind-merge class
                          list, so the gray badge's computed colors are the
                          rendered ones and clear 4.5:1 in both themes. */}
                      <StatusBadge
                        status={status}
                        className={cn(
                          "shrink-0",
                          isDisabled &&
                            "border-transparent bg-muted text-muted-foreground",
                        )}
                      />
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        )}
        {!isError ? <div ref={sentinelRef} aria-hidden className="h-px" /> : null}
      </CardContent>
      {/* The empty row above already says the list is empty: no "All 0
          checks shown" footer under it. */}
      {isError || checks.length === 0 ? null : isNextPageError ? (
        <CardFooter className="block border-t p-4" data-testid="checks-glance-next-error">
          <SectionError onRetry={fetchNextPage} />
        </CardFooter>
      ) : hasNextPage || isFetchingNextPage ? (
        <CardFooter
          className="justify-center gap-2 border-t py-2.5 text-xs text-muted-foreground"
          data-testid="checks-glance-loading-more"
        >
          <Loader2 className="h-4 w-4 animate-spin" aria-hidden />
          {t("glance.loadingMore")}
        </CardFooter>
      ) : (
        <CardFooter
          className="justify-center border-t bg-muted/20 py-2.5 text-xs text-muted-foreground"
          data-testid="checks-glance-end"
        >
          {t("glance.allShown", { count: checks.length })}
        </CardFooter>
      )}
    </Card>
  );
}

/**
 * The plain, non-interactive grouping header label — "RabbitMQ — 2/6 down".
 *
 * Not collapsible, by decision: there is no per-group open/closed state worth
 * persisting across filters and pagination, and the incidents list renders the
 * same header the same way.
 */
function groupHeaderLabel(
  row: IncidentGroupRow,
  t: (key: string, opts: Record<string, unknown>) => string,
): string {
  const { down, total } = groupHeaderCounts(row);

  return total === undefined
    ? t("group.header", { name: row.group!.name, down })
    : t("group.headerWithTotal", { name: row.group!.name, down, total });
}

interface CurrentIssuesCardProps {
  org: string;
  incidents: IncidentDetail[];
  openPublications: OpenPublication[];
  publicOnly: OpenPublication[];
  /** Reused from the page's own query purely to map checkUid → check group. */
  checks: Check[];
  isError: boolean;
  onRetry: () => void;
  tickNow: number;
  /** A dashboard filter is active, but these incidents are the org's. */
  orgWide?: boolean;
}

/** Everything wrong right now: the active incidents, with what the public pages
 * say about each, then the public entries left open without one. */
function CurrentIssuesCard({
  org,
  incidents,
  openPublications,
  publicOnly,
  checks,
  isError,
  onRetry,
  tickNow,
  orgWide,
}: CurrentIssuesCardProps) {
  const { t } = useTranslation("dashboard");
  const { t: tIncidents } = useTranslation("incidents");

  // Read-time aggregation (spec 2026-08-24-14): incidents are per-check, and
  // the "RabbitMQ — 2/6 down" consolidation is rebuilt here rather than baked
  // into the row. Same grouping helper the incidents list uses, so the two
  // surfaces cannot drift.
  const publicByIncident = publicationsByIncident(openPublications);
  const { data: checkGroups } = useCheckGroups(org);
  const rows = groupIncidentsByCheckGroup(incidents, checks, checkGroups);

  return (
    <Card data-testid="active-incidents">
      <CardHeader className="flex flex-row items-center justify-between space-y-0 py-4">
        <CardTitle className="flex items-center gap-2 text-base">
          {t("activeIncidents.title")}
          {orgWide ? (
            // The incidents do not follow the dashboard filter yet.
            <Badge variant="outline" className="font-normal" data-testid="active-incidents-all-checks">
              {t("filters.allChecks")}
            </Badge>
          ) : null}
        </CardTitle>
        <Button asChild variant="ghost" size="sm" className="gap-1 text-xs font-medium text-primary">
          <Link
            to="/orgs/$org/incidents"
            params={{ org }}
            search={{
              state: "active" as const,
              showSuppressed: undefined,
              checkUid: undefined,
            }}
          >
            {t("activeIncidents.footer")}
          </Link>
        </Button>
      </CardHeader>
      <CardContent className="p-0">
        {isError ? (
          <div className="p-6">
            <SectionError onRetry={onRetry} />
          </div>
        ) : incidents.length === 0 && publicOnly.length === 0 ? (
          <div className="flex items-center justify-center gap-2 border-t py-6 text-sm text-muted-foreground">
            <CheckCircle className="h-5 w-5 text-status-ok" />
            <span>{t("activeIncidents.empty")}</span>
          </div>
        ) : (
          <ul className="divide-y border-t">
            {rows.map((row) => (
              <Fragment key={row.key}>
                {row.group ? (
                  <li
                    className="flex items-center gap-2 bg-muted/30 px-4 py-1.5 text-xs font-medium text-muted-foreground sm:px-6"
                    data-testid="incident-group-header"
                    data-check-group-uid={row.group.uid}
                  >
                    <Layers className="h-3.5 w-3.5 shrink-0" />
                    <span>{groupHeaderLabel(row, tIncidents)}</span>
                  </li>
                ) : null}
                {row.incidents.map((incident) => (
                  <li key={incident.uid}>
                    <Link
                      to="/orgs/$org/incidents/$incidentUid"
                      params={{ org, incidentUid: incident.uid! }}
                      className="flex items-center justify-between gap-3 px-4 py-2.5 transition-colors hover:bg-muted/50 sm:px-6"
                    >
                      <div className="flex min-w-0 items-center gap-3">
                        <AlertTriangle className="h-4 w-4 shrink-0 text-status-error" />
                        <div className="min-w-0">
                          <div
                            className="truncate text-sm font-medium"
                            data-testid="active-incident-title"
                            data-incident-title={incident.title}
                          >
                            {(incident.title &&
                              localizeGenerated(t, incident.titleI18n, incident.title)) ||
                              t("activeIncidents.untitled")}
                          </div>
                          {incident.checkName ? (
                            <div
                              className="truncate text-xs text-muted-foreground"
                              data-testid="active-incident-check-name"
                              data-check-name={incident.checkName}
                            >
                              {incident.checkName}
                            </div>
                          ) : null}
                          {(publicByIncident.get(incident.uid ?? "") ?? []).map(
                            ({ page, publication }) => (
                              <div
                                key={publication.uid}
                                className="mt-0.5 flex min-w-0 items-center gap-1 text-xs text-muted-foreground"
                                data-testid="active-incident-public-state"
                                data-state={publication.state}
                              >
                                <Globe className="h-3 w-3 shrink-0" />
                                <span className="truncate">
                                  {t("activeIncidents.publicState", {
                                    page: page.name,
                                    state: publicationStateLabel(
                                      tIncidents,
                                      publication.state,
                                    ),
                                  })}
                                </span>
                              </div>
                            ),
                          )}
                        </div>
                      </div>
                      {incident.startedAt ? (
                        <span className="flex shrink-0 items-center gap-1 text-xs tabular-nums text-muted-foreground">
                          <Clock className="h-3 w-3" />
                          {formatRelative(
                            new Date(incident.startedAt),
                            tickNow,
                          )}
                        </span>
                      ) : null}
                    </Link>
                  </li>
                ))}
              </Fragment>
            ))}
            {publicOnly.map((issue) => (
              <PublicOnlyIssueRow
                key={issue.publication.uid}
                org={org}
                issue={issue}
                openedAgo={formatRelative(
                  new Date(issue.publication.publishedAt),
                  tickNow,
                )}
              />
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  );
}
