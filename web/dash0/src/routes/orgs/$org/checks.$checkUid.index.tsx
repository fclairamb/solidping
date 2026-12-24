import { useState, useEffect, useMemo } from "react";
import {
  ChartViewSwitch,
  TimingChartCard,
} from "@/components/checks/timing-chart";
import { useAuth } from "@/contexts/AuthContext";
import { useIsDemoSession } from "@/hooks/use-is-demo-session";
import { canDemoEditCheck } from "@/lib/demo";
import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { computeDurationStats } from "@/lib/duration-stats";
import { computeDurationTrend, previousWindowFor } from "@/lib/duration-trend";
import { FlaskConical } from "lucide-react";
import {
  useCheck,
  useResults,
  useChartWindowResults,
  useArchivedWindowResults,
  useIncidents,
  useRegions,
} from "@/api/hooks";
import {
  stretchWhileLive,
  useLiveSubscription,
  useScopeError,
  useScopeLive,
} from "@/contexts/LiveEventsContext";
import { useDocumentTitle } from "@/lib/use-document-title";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  ARCHIVE_MAX_RESULTS,
  showArchivedDetail,
  archiveHintFor,
  isPastRawWindow,
  withArchivedDetail,
  type TimeRange,
} from "@/lib/chart-window";
import { sortRegionSlugs } from "@/lib/region-label";
import { parsePeriodMs } from "@/lib/check-detail-format";
import { Skeleton } from "@/components/ui/skeleton";
import { QueryErrorView } from "@/components/shared/error-views";
import { isPassiveCheckType } from "@/lib/check-scheduling";
import { CheckPublicationHint } from "@/components/checks/check-publication-hint";
import { CheckSummaryCards } from "@/components/checks/check-summary-cards";
import { ResponseTimeChart } from "@/components/checks/response-time-chart";
import { AvailabilityTable } from "@/components/checks/availability-table";
import { DependenciesCard } from "@/components/checks/dependencies-card";
import {
  PromotedDiscoveryCard,
  SourceDiscoveryCard,
} from "@/components/checks/detail/check-discovery-cards";
import { CheckDetailHeader } from "@/components/checks/detail/check-detail-header";
import { CheckTabsWithCount } from "@/components/knowledge/knowledge-tabs-count";
import {
  CheckTemplatePanel,
  CheckTemplateSourceNote,
  TemplateLinkedChecks,
  TemplateSharePanel,
} from "@/components/checks/templates";
import { CheckDetailNotices } from "@/components/checks/detail/check-detail-notices";
import { CheckConfigurationCard } from "@/components/checks/detail/check-configuration-card";
import { CheckLastResultCard } from "@/components/checks/detail/check-last-result-card";
import { CheckTypeCards } from "@/components/checks/detail/check-type-cards";
import { CheckRecentResultsCard } from "@/components/checks/detail/check-recent-results-card";
import { CheckRecentIncidentsCard } from "@/components/checks/detail/check-recent-incidents-card";
import { DurationStatsStrip } from "@/components/checks/detail/duration-stats-strip";

// The page's sections live in components/checks/detail/: this route owns the
// URL state, the queries they share (the chart window, regions, incidents) and
// the layout.

/**
 * Check-detail search schema. `graphFrom` / `graphTo` / `graphSelected` are
 * declared **optional** so the ~20 existing literal navigations to this route
 * (which pass only the original four keys) keep compiling — omitting an
 * optional key is legal, whereas a required key would force every call site to
 * add all three.
 */
interface CheckDetailSearch {
  graphPeriod?: TimeRange;
  graphFull?: true;
  // Single region scope shared by the chart, Recent Results table, and the
  // duration-stats strip — selecting a region anywhere on the page filters
  // all three together (spec 2026-08-13-02). No back-compat for the old
  // split `graphRegion`/`resultsRegion` keys: an old deep link carrying
  // either simply falls back to "All regions" since validateSearch ignores
  // unrecognized keys.
  region?: string;
  graphFrom?: number;
  graphTo?: number;
  graphSelected?: string;
  /** Chart view of an HTTP check: absent is the response time chart. */
  graphView?: "timing";
  /**
   * Opens the "Publish on a status page" dialog on mount. Deep-linked from the
   * post-create line on `checks/new` (spec 2026-09-16-11), so the one moment a
   * user wonders where their new check went is one click from the answer.
   */
  publish?: boolean;
  /** Set by `checks/new` after a create: shows the inline publication hint. */
  created?: boolean;
  /** "down": the Recent Results table lists failed runs only (down, timeout,
   * error, as the results endpoint's `status=down` filter groups them). */
  resultStatus?: "down";
}

export const Route = createFileRoute("/orgs/$org/checks/$checkUid/")({
  validateSearch: (search: Record<string, unknown>): CheckDetailSearch => ({
    graphPeriod: (["hour", "day", "week", "month", "year"].includes(
      search.graphPeriod as string,
    )
      ? search.graphPeriod
      : undefined) as TimeRange | undefined,
    // TanStack Router's default search parser already coerces "true"/"false"
    // query-string values to native booleans before validateSearch runs, so a
    // bare `=== "true"` string comparison silently always evaluates to false
    // (see login.tsx's `session_expired` fix for the same bug class).
    graphFull:
      search.graphFull === true || search.graphFull === "true"
        ? true
        : undefined,
    region: typeof search.region === "string" ? search.region : undefined,
    // Drag-to-zoom X (time) window, epoch-ms. Maps onto the results endpoint's
    // periodStartAfter/periodEndBefore so a shared link fetches just this
    // window. Coerced to a finite number; anything else → undefined (full
    // default range). The chart treats the zoom as active only when from < to.
    graphFrom: coerceEpochMs(search.graphFrom),
    graphTo: coerceEpochMs(search.graphTo),
    // The currently-highlighted result (its pinned detail box); persisted so a
    // shared link reproduces the selection.
    graphSelected:
      typeof search.graphSelected === "string" && search.graphSelected !== ""
        ? search.graphSelected
        : undefined,
    graphView: search.graphView === "timing" ? "timing" : undefined,
    // Same coercion story as graphFull above: the default parser has already
    // turned "true" into a boolean by the time this runs.
    publish:
      search.publish === true || search.publish === "true" ? true : undefined,
    created:
      search.created === true || search.created === "true" ? true : undefined,
    resultStatus: search.resultStatus === "down" ? "down" : undefined,
  }),
  component: CheckDetailPage,
});

/** Coerce a search value to a finite epoch-ms number, else undefined. The
 * TanStack default parser already turns a bare numeric query value into a
 * number, but tolerate a string form too for hand-edited/deep-linked URLs. */
function coerceEpochMs(value: unknown): number | undefined {
  if (typeof value === "number" && Number.isFinite(value)) return value;
  if (typeof value === "string" && value !== "") {
    const n = Number(value);
    if (Number.isFinite(n)) return n;
  }
  return undefined;
}

function CheckDetailPage() {
  const { t } = useTranslation(["checks", "common"]);
  const { org, checkUid } = Route.useParams();
  const {
    graphPeriod,
    graphFull,
    region,
    graphFrom,
    graphTo,
    graphSelected,
    graphView,
    publish,
    created,
    resultStatus,
  } = Route.useSearch();
  const navigate = useNavigate();
  const { user: authUser } = useAuth();
  const [publishOpen, setPublishOpen] = useState(publish === true);

  const { data: check, isLoading, error, refetch } = useCheck(org, checkUid);
  // The detail header's h1 is the check's name (or slug/uid short form while
  // loading); the tab title follows it, so a check detail page is titled
  // after its check and stays distinct from the checks list.
  useDocumentTitle(check?.name || check?.slug || checkUid.slice(0, 8));

  const isDemoSession = useIsDemoSession();
  const { t: tOrg } = useTranslation(["org"]);
  const ownsThisCheck = canDemoEditCheck(
    isDemoSession,
    authUser?.uid,
    check?.createdBy,
  );

  const periodMs = useMemo(() => parsePeriodMs(check?.period), [check?.period]);


  // Subscribe with the canonical uid from the loaded check, never the raw
  // route param — `$checkUid` also accepts a slug (the REST fetch above
  // resolves either via GetCheckByUidOrSlug), but the realtime WS scope is
  // validated by a uid-only lookup server-side, so a slug is rejected with
  // NOT_FOUND. Gate the subscription until the check has resolved: passing
  // `undefined` is a no-op (see useLiveSubscription/useScopeLive), so this
  // never subscribes with a stale/wrong identifier while loading.
  const canonicalUid = check?.uid;
  const checkScope = canonicalUid
    ? { entity: "check" as const, uid: canonicalUid }
    : undefined;

  // Watch this check (status/results) and the org's incidents collection —
  // an open/resolved incident for this check must reflect live too.
  useLiveSubscription(checkScope);
  useLiveSubscription({ entity: "incidents" });
  const checkLive = useScopeLive(checkScope);
  const checkLiveError = useScopeError(checkScope);

  // While the check has never produced a real result, poll fast enough that
  // a freshly-created check shows its first real status without making the
  // user wait for a full check period. Cap the fast phase so a stuck worker
  // can't trigger runaway polling at 1.5 s.
  // When this check's live subscription is acked, the first result arrives
  // as a hint-driven invalidation, so the hot poll is skipped entirely and
  // the regular interval stretches to the lazy safety net.
  //
  // `lastResult` is absent (not a "created"-status object) for a check that
  // has never run: the API excludes the non-terminal "created" placeholder
  // row from lastResult entirely (spec 2026-08-18-03) rather than surfacing
  // it as if it were a real result, so pending-first-run is now "no
  // lastResult at all", not "lastResult.status === created".
  const isLive = checkLive;
  const fastPollMs = 1500;
  const fastPollWindowMs = 30_000;
  const isPendingFirstRun = !check?.lastResult;
  const [withinFastWindow, setWithinFastWindow] = useState(true);
  useEffect(() => {
    const id = setTimeout(() => setWithinFastWindow(false), fastPollWindowMs);
    return () => clearTimeout(id);
  }, []);

  const refetchInterval = isLive
    ? stretchWhileLive(periodMs ?? 0, isLive)
    : isPendingFirstRun && withinFastWindow
      ? fastPollMs
      : periodMs;

  // Re-fetch check (with lastResult) at the same interval
  useCheck(org, checkUid, {
    refetchInterval,
  });

  // The SAME two-pass window the chart draws, through the same hook — so the
  // react-query keys are identical and these are cache hits, not a second round
  // of HTTP requests. Used to derive the observed-region set for the results
  // filter and the tier-aware duration stats strip, both scoped to the chart's
  // current graphPeriod window — one page, one time window, per the spec.
  const graphTimeRange = graphPeriod ?? "day";
  // A zoom is active only for a well-formed forward window; when set, the same
  // window is fed to the hook here as in the chart, keeping these cache hits.
  const graphZoom = useMemo(
    () =>
      graphFrom != null && graphTo != null && graphTo > graphFrom
        ? { from: graphFrom, to: graphTo }
        : undefined,
    [graphFrom, graphTo],
  );
  // One anchor, advanced every minute, feeds BOTH the current window and the
  // previous one, so the previous window always ends exactly where the current
  // one starts (same length) and both refetch with fresh bounds on a tab left
  // open.
  const [windowNow, setWindowNow] = useState(() => Date.now());
  useEffect(() => {
    const id = setInterval(() => setWindowNow(Date.now()), 60_000);
    return () => clearInterval(id);
  }, []);
  const { data: chartWindowResults, rollupRows: windowRollupRows } =
    useChartWindowResults(
      org,
      checkUid,
      { timeRange: graphTimeRange, periodMs, zoom: graphZoom, now: windowNow },
      { rawRefetchInterval: refetchInterval },
    );

  const { data: regionsData } = useRegions(org);

  const observedRegions = useMemo(() => {
    const set = new Set<string>();
    for (const r of chartWindowResults?.data ?? []) {
      if (r.region) set.add(r.region);
    }
    return sortRegionSlugs(regionsData?.regions, Array.from(set));
  }, [chartWindowResults, regionsData]);

  // Stale-selection guard, mirroring the chart's own effectiveRegion: only
  // honor ?region= when that slug is actually present in the current
  // window's observed regions. A stale deep link (regions changed, data aged
  // out) falls back to "All" instead of silently emptying the table.
  const effectiveRegion =
    region && observedRegions.includes(region) ? region : undefined;

  // Archived detail of a zoomed past window (spec 2026-11-28-02): the raw rows
  // a compaction deleted are read back by the server from the result archive.
  // The hint comes from the rollup rows the chart already loaded. The click is
  // remembered per window, so zooming elsewhere shows the button again (above
  // the chart and above the results table). Up to ARCHIVE_CHART_AUTO_MAX results
  // the page acts as if it had been clicked, and the chart draws the same rows
  // (spec 2026-11-29-01): one fetch, all pages, after the rollup points.
  const archiveHint = useMemo(
    () =>
      isPastRawWindow(graphZoom, windowNow)
        ? archiveHintFor(windowRollupRows)
        : null,
    [graphZoom, windowNow, windowRollupRows],
  );
  const archiveWindowKey = graphZoom ? `${graphZoom.from}-${graphZoom.to}` : "";
  const [archivedShownFor, setArchivedShownFor] = useState("");
  const showArchived = showArchivedDetail(
    archiveHint,
    archivedShownFor === archiveWindowKey,
  );
  const { data: archivedAll, isLoading: archivedLoading } =
    useArchivedWindowResults(org, {
      checkUid,
      periodStartAfter: graphZoom
        ? new Date(graphZoom.from).toISOString()
        : undefined,
      periodEndBefore: graphZoom
        ? new Date(graphZoom.to).toISOString()
        : undefined,
      with: "durationMs,region,failureReason",
      pageSize: 1000,
      maxResults: ARCHIVE_MAX_RESULTS,
      enabled: showArchived,
    });
  // The chart draws the rows as soon as there are some; an empty answer (a
  // probe that found nothing) leaves the rollups. The archive may cover only
  // part of the window (archiving started inside it): the rollup buckets it has
  // nothing under stay drawn.
  const archivedChartRows = useMemo(
    () =>
      showArchived && archivedAll && archivedAll.length > 0
        ? withArchivedDetail(chartWindowResults?.data ?? [], archivedAll)
        : undefined,
    [showArchived, archivedAll, chartWindowResults],
  );
  const archivedTableRows = useMemo(
    () =>
      archivedAll?.filter(
        (r) =>
          (!effectiveRegion || r.region === effectiveRegion) &&
          (resultStatus !== "down" ||
            ["down", "timeout", "error"].includes(r.status ?? "")),
      ),
    [archivedAll, effectiveRegion, resultStatus],
  );
  const archivedProbeEmpty =
    showArchived &&
    archiveHint?.kind === "available" &&
    archiveHint.probe &&
    !archivedLoading &&
    (archivedAll?.length ?? 0) === 0;

  // Single navigate shared by the chart's region chips/controlled prop, the
  // Recent Results filter chips, and the region badge in each result row —
  // selecting a region anywhere scopes chart + Recent Results + stats
  // together (spec 2026-08-13-02). `replace: true` since this is an
  // incidental refinement, not primary navigation. Clearing graphSelected is
  // a deliberate judgment call: a pinned point may belong to a region the new
  // filter excludes, so drop the pin rather than leave a stale/unanchored box
  // (see response-time-chart.tsx's own effectiveRegion guard, which behaves
  // the same way for the chart's dot-selection state).
  //
  // Every in-page refinement here (region, period, zoom, view, selection)
  // passes `resetScroll: false`: the router otherwise scrolls the window back
  // to the top on each click, losing the reader's place in the page.
  // Toggles the Recent Results table between every run and failed runs only.
  const toggleFailuresOnly = () => {
    navigate({
      to: ".",
      search: (prev) => ({
        ...prev,
        resultStatus: prev.resultStatus === "down" ? undefined : "down",
      }),
      replace: true,
      resetScroll: false,
    });
  };

  const setRegion = (nextRegion: string | undefined) => {
    navigate({
      to: ".",
      search: (prev) => ({
        ...prev,
        region: nextRegion,
        graphSelected: undefined,
      }),
      replace: true,
      resetScroll: false,
    });
  };

  const durationStats = useMemo(
    () =>
      computeDurationStats(
        archivedChartRows ?? chartWindowResults?.data ?? [],
        effectiveRegion,
      ),
    [archivedChartRows, chartWindowResults, effectiveRegion],
  );

  // The immediately preceding window of equal length, fetched through the same
  // tier-aware hook (rollup and raw as separate queries, never one query
  // straddling the split) as a zoom window ending where the current one starts.
  const previousWindow = useMemo(
    () => previousWindowFor(graphTimeRange, graphZoom, windowNow),
    [graphTimeRange, graphZoom, windowNow],
  );
  const { data: previousWindowResults, isLoading: previousWindowLoading } =
    useChartWindowResults(
      org,
      checkUid,
      { timeRange: graphTimeRange, periodMs, zoom: previousWindow },
      { rawRefetchInterval: refetchInterval },
    );
  const durationTrend = useMemo(
    () =>
      previousWindowLoading
        ? null
        : computeDurationTrend(
            durationStats,
            computeDurationStats(
              previousWindowResults?.data ?? [],
              effectiveRegion,
            ),
          ),
    [
      durationStats,
      previousWindowResults,
      previousWindowLoading,
      effectiveRegion,
    ],
  );


  const durationStatsStrip = durationStats ? (
    <DurationStatsStrip
      durationStats={durationStats}
      durationTrend={durationTrend}
      timeRange={graphTimeRange}
      effectiveRegion={effectiveRegion}
      observedRegionCount={observedRegions.length}
      regions={regionsData?.regions}
    />
  ) : null;

  // Passive checks (heartbeat, email) interleave two kinds of raw row that
  // look identical in this table — the beat, and the scheduler's own
  // evaluation of the schedule (spec 2026-09-02-04) — so for those types only
  // we also pull `output` and badge the evaluations. Deliberately NOT widened
  // for other types: nothing else in this table needs the payload, and the
  // chart-window query (which fetches far more rows) is untouched.
  const isPassiveCheck = isPassiveCheckType(check?.type);

  const { data: results } = useResults(org, {
    checkUid,
    size: 10,
    region: effectiveRegion,
    status: resultStatus,
    with: isPassiveCheck
      ? "durationMs,region,output,failureReason"
      : "durationMs,region,failureReason",
    refetchInterval,
  });

  const tableRows = showArchived
    ? (archivedTableRows ?? undefined)
    : results?.data;

  // Always send the resolved UUID, never the raw route param — `checkUid`
  // may be a slug, and unlike /results and the other check-scoped queries on
  // this page, /incidents does not resolve a slug filter (issue #127: a
  // slug-addressed page 500ed loading incidents). Gate on check.uid so the
  // query fires only once the check has resolved.
  const { data: incidents } = useIncidents(org, {
    checkUid: check?.uid,
    size: 100,
    enabled: !!check?.uid,
  });

  // Degraded episodes, as chart bands. An OPEN episode has no `to`: the chart
  // extends it to its own right edge rather than this component reading the
  // clock during render (which is impure, and which the lint rules reject).
  const degradedSpans = useMemo(() => {
    const rows = incidents?.data ?? [];
    return rows
      .filter((incident) => incident.kind === "degraded" && incident.startedAt)
      .map((incident) => ({
        from: new Date(incident.startedAt as string).getTime(),
        to: incident.resolvedAt
          ? new Date(incident.resolvedAt).getTime()
          : undefined,
      }))
      .filter(
        (span) =>
          Number.isFinite(span.from) &&
          (span.to == null || span.to > span.from),
      );
  }, [incidents]);


  if (isLoading) {
    return (
      <div className="space-y-6">
        <div className="flex items-center gap-4">
          <Skeleton className="h-10 w-10 rounded" />
          <Skeleton className="h-8 w-48" />
        </div>
        <Skeleton className="h-48 rounded-lg" />
        <Skeleton className="h-64 rounded-lg" />
      </div>
    );
  }

  if (error) {
    return (
      <QueryErrorView
        error={error}
        org={org}
        resource={t("checks:title")}
        backTo="/orgs/$org/checks"
        backLabel={t("checks:detail.backToChecks")}
        onRetry={() => refetch()}
      />
    );
  }

  if (!check) {
    return (
      <div className="text-center py-12">
        <p className="text-muted-foreground mb-4">
          {t("checks:detail.notFound")}
        </p>
        <Link to="/orgs/$org/checks" params={{ org }}>
          <Button variant="outline">{t("checks:detail.backToChecks")}</Button>
        </Link>
      </div>
    );
  }

  return (
    <div className="space-y-6">
      {/* The deletion IS the conversion hook (spec 2026-09-06-02). A visitor
          looking at a check they just made needs to be told it is temporary
          while they still care about it; one looking at a seeded catalogue
          check needs to be told why the edit button is not there. */}
      {isDemoSession && (
        <Alert data-testid="demo-check-note">
          <FlaskConical />
          <AlertDescription>
            {ownsThisCheck
              ? tOrg("org:demo.checkExpires")
              : tOrg("org:demo.seededCheck")}
          </AlertDescription>
        </Alert>
      )}
      <CheckDetailHeader
        org={org}
        checkUid={checkUid}
        check={check}
        isPendingFirstRun={isPendingFirstRun}
        checkLiveError={checkLiveError}
        publishOpen={publishOpen}
        onPublishOpenChange={setPublishOpen}
      />

      <CheckTabsWithCount org={org} checkUid={checkUid} active="main" />

      {/* A template never runs (spec 2026-12-17-30): no results, incidents
          or badges, its address and the way to create a check from it. */}
      {check.template ? (
        <>
          <CheckTemplatePanel org={org} check={check} />
          <TemplateSharePanel org={org} check={check} />
          <TemplateLinkedChecks org={org} check={check} />
          <CheckConfigurationCard org={org} check={check} regions={regionsData?.regions} />
        </>
      ) : (
      <>
      <CheckTemplateSourceNote org={org} check={check} />

      {created === true && (
        <CheckPublicationHint
          org={org}
          check={check}
          onPublish={() => setPublishOpen(true)}
        />
      )}
      <CheckDetailNotices
        org={org}
        check={check}
        regions={regionsData?.regions}
        periodMs={periodMs}
      />


      {/* Summary cards */}
      <CheckSummaryCards
        org={org}
        check={check}
        totalIncidents={incidents?.total ?? incidents?.data?.length ?? 0}
      />

      {/* Chart view switch (HTTP only): response time or phase timing. */}
      {check.type === "http" && (
        <div className="flex justify-end">
          <ChartViewSwitch
            value={graphView === "timing" ? "timing" : "response"}
            onChange={(view) =>
              navigate({
                to: ".",
                search: (prev) => ({
                  ...prev,
                  graphView: view === "timing" ? "timing" : undefined,
                }),
                replace: true,
                resetScroll: false,
              })
            }
          />
        </div>
      )}

      {/* Response time chart */}
      {check.type === "http" && graphView === "timing" ? (
        <TimingChartCard
          org={org}
          checkUid={checkUid}
          periodMs={periodMs}
          timeRange={graphPeriod ?? "day"}
          zoomFrom={graphFrom}
          zoomTo={graphTo}
          fullRange={graphFull ?? false}
          onFullRangeChange={(full) =>
            navigate({
              to: ".",
              search: (prev) => ({
                ...prev,
                graphFull: full ? true : undefined,
              }),
              replace: true,
              resetScroll: false,
            })
          }
          onTimeRangeChange={(range) =>
            navigate({
              to: ".",
              search: (prev) => {
                const nextPeriod = range !== "day" ? range : undefined;
                // As on the response time chart, a new range drops the zoom.
                return {
                  ...prev,
                  graphPeriod: nextPeriod,
                  ...(nextPeriod !== prev.graphPeriod
                    ? {
                        graphFrom: undefined,
                        graphTo: undefined,
                        graphSelected: undefined,
                      }
                    : {}),
                };
              },
              replace: true,
              resetScroll: false,
            })
          }
          onZoomChange={(from, to) =>
            navigate({
              to: ".",
              search: (prev) => ({
                ...prev,
                graphFrom: from,
                graphTo: to,
                ...(from == null || to == null
                  ? { graphSelected: undefined }
                  : {}),
              }),
              replace: true,
              resetScroll: false,
            })
          }
        />
      ) : (
        <ResponseTimeChart
          org={org}
          checkUid={checkUid}
          periodMs={periodMs}
          createdAt={check.createdAt}
          initialPeriod={graphPeriod}
          initialFullRange={graphFull}
          region={region}
          onRegionChange={setRegion}
          // The strip is intentionally rendered below the chart (not next to the
          // region filter in the chart header), inside the same card.
          footer={durationStatsStrip}
          zoomFrom={graphFrom}
          zoomTo={graphTo}
          archivedRows={archivedChartRows}
          archivedLoading={showArchived && archivedLoading}
          archivedTotal={
            archiveHint?.kind === "available" && !showArchived
              ? archiveHint.total
              : undefined
          }
          onShowArchived={() => setArchivedShownFor(archiveWindowKey)}
          selectedUid={graphSelected}
          degradedSpans={degradedSpans}
          onSettingsChange={(period, full) =>
            navigate({
              to: ".",
              // Functional form so the region param (shared with Recent
              // Results/stats) survives chart period/range changes instead of
              // being wiped by this literal-object search.
              search: (prev) => {
                const nextPeriod = period !== "day" ? period : undefined;
                // Changing the time range invalidates the zoom window (and its
                // selected point), which belongs to the previous range's context.
                const periodChanged = nextPeriod !== prev.graphPeriod;
                return {
                  ...prev,
                  graphPeriod: nextPeriod,
                  graphFull: full ? true : undefined,
                  ...(periodChanged
                    ? {
                        graphFrom: undefined,
                        graphTo: undefined,
                        graphSelected: undefined,
                      }
                    : {}),
                };
              },
              replace: true,
              resetScroll: false,
            })
          }
          onZoomChange={(from, to) =>
            navigate({
              to: ".",
              search: (prev) => ({
                ...prev,
                graphFrom: from,
                graphTo: to,
                // Reset (from/to cleared) also clears the selected point (spec §4).
                ...(from == null || to == null
                  ? { graphSelected: undefined }
                  : {}),
              }),
              replace: true,
              resetScroll: false,
            })
          }
          onSelectChange={(uid) =>
            navigate({
              to: ".",
              search: (prev) => ({ ...prev, graphSelected: uid }),
              replace: true,
              resetScroll: false,
            })
          }
        />
      )}

      {/* Availability table */}
      <AvailabilityTable
        org={org}
        checkUid={checkUid}
        refetchInterval={refetchInterval}
      />

      <div className="grid grid-cols-1 gap-6 md:grid-cols-2">
        <CheckConfigurationCard
          org={org}
          check={check}
          regions={regionsData?.regions}
        />
        <CheckLastResultCard org={org} checkUid={checkUid} check={check} />
      </div>

      <CheckTypeCards
        org={org}
        checkUid={checkUid}
        check={check}
        canEdit={ownsThisCheck}
      />

      <SourceDiscoveryCard org={org} check={check} />
      <PromotedDiscoveryCard org={org} check={check} />

      <DependenciesCard org={org} checkUid={checkUid} />

      <CheckRecentResultsCard
        org={org}
        checkUid={checkUid}
        tableRows={tableRows}
        isPassiveCheck={isPassiveCheck}
        resultStatus={resultStatus}
        onToggleFailuresOnly={toggleFailuresOnly}
        observedRegions={observedRegions}
        effectiveRegion={effectiveRegion}
        regions={regionsData?.regions}
        onRegionChange={setRegion}
        archiveHint={archiveHint}
        showArchived={showArchived}
        archivedProbeEmpty={archivedProbeEmpty}
        onShowArchived={() => setArchivedShownFor(archiveWindowKey)}
      />

      <CheckRecentIncidentsCard
        org={org}
        checkUid={check.uid}
        incidents={incidents?.data}
      />
      </>
      )}
    </div>
  );
}
