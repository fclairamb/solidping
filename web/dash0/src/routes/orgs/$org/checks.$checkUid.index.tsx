import { useState, useEffect, useMemo, useRef } from "react";
import {
  ChartViewSwitch,
  TimingChartCard,
} from "@/components/checks/timing-chart";
import { HttpTimingCard } from "@/components/checks/http-timing-card";
import { ResetHistoryDialog } from "@/components/checks/reset-history-dialog";
import { useAuth } from "@/contexts/AuthContext";
import { useIsDemoSession } from "@/hooks/use-is-demo-session";
import { canDemoEditCheck } from "@/lib/demo";
import { buildCurlCommand, curlCommandHasPlaceholders } from "@/lib/curl-command";
import {
  createFileRoute,
  Link,
  useNavigate,
  useRouter,
} from "@tanstack/react-router";
import { Trans, useTranslation } from "react-i18next";
import type { IncidentDetail } from "@/api/hooks";
import { flappingSummaryParams } from "@/lib/flap-summary";
import { computeDurationStats } from "@/lib/duration-stats";
import { computeDurationTrend, previousWindowFor } from "@/lib/duration-trend";
import {
  AlertTriangle,
  BadgeCheck,
  BookOpen,
  Check as CheckIcon,
  Clock,
  Copy,
  Ellipsis,
  ExternalLink,
  Globe,
  Hash,
  History,
  Eraser,
  Link2,
  MapPin,
  Loader2,
  Pencil,
  Power,
  Terminal,
  Timer,
  Trash2,
  X,
  FlaskConical,
} from "lucide-react";
import { toast } from "sonner";
import {
  useCheck,
  useCloneCheck,
  useDeleteCheck,
  useUpdateCheck,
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
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Badge, badgeVariants } from "@/components/ui/badge";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import {
  ARCHIVE_MAX_RESULTS,
  showArchivedDetail,
  archiveHintFor,
  isPastRawWindow,
  withArchivedDetail,
  type TimeRange,
} from "@/lib/chart-window";
import { regionDisplayLabel, sortRegionSlugs } from "@/lib/region-label";
import { Skeleton } from "@/components/ui/skeleton";
import { checkTargetOf } from "@/lib/check-target";
import { CheckRegionOutageBanner } from "@/components/shared/region-outage-banner";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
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
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { StatusBadge } from "@/components/shared/status-badge";
import { IncidentKindChip } from "@/components/shared/incident-kind-chip";
import {
  incidentKindTextClass,
  incidentRowClass,
  incidentStateLabel,
} from "@/lib/incident-kind";
import { TunnelDependents, TunnelVia } from "@/components/checks/tunnel-detail";
import {
  DeliverySources,
  DeliveryVia,
} from "@/components/checks/smtp-delivery-detail";
import {
  CheckTypeBadge,
  CheckTypeIcon,
  translatedCheckTypeLabel,
} from "@/components/shared/check-type-identity";
import {
  EmailEndpoint,
  HeartbeatEndpoint,
} from "@/components/checks/check-endpoints";
import { formatDurationCoarse } from "@/components/shared/relative-time";
import { TimeAgo } from "@/components/ui/time-ago";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { StoredResultSteps } from "@/components/checks/stored-result-steps";
import { parseSteps, STEPS_OUTPUT_KEY } from "@/lib/check-steps";
import { lastRealResultAt } from "@/lib/check-freshness";
import { docsHrefForType } from "@/components/shared/check-type-docs-anchors";
import { SloCoverageChip } from "@/components/slos/slo-coverage-chip";
import { QueryErrorView } from "@/components/shared/error-views";
import { NeedsResealAlert } from "@/components/checks/needs-reseal-alert";
import { RegionWarningsAlert } from "@/components/checks/region-warnings-alert";
import { CheckPublicationHint } from "@/components/checks/check-publication-hint";
import { PublishOnStatusPageDialog } from "@/components/checks/publish-on-status-page-dialog";
import { CheckSummaryCards } from "@/components/checks/check-summary-cards";
import { AIAuthoredDetail } from "@/components/checks/ai-authored-detail";
import { CheckConfigView } from "@/components/checks/check-config-view";
import {
  RegionFreshnessList,
  StaleSince,
} from "@/components/checks/check-freshness";
import { CheckPlacementDetail } from "@/components/checks/check-placement";
import { CheckRegionalIssueBanner } from "@/components/checks/regional-issue-banner";
import { SslChainCard } from "@/components/checks/ssl-chain-card";
import { DockerRestartLoopCard } from "@/components/checks/docker-restart-loop-card";
import { DnsblCard, DNSBL_OUTPUT_KEYS } from "@/components/checks/dnsbl-card";
import { DnsChangesCard } from "@/components/checks/dns-changes-card";
import { CrawlCard } from "@/components/checks/crawl-card";
import { HealthCard } from "@/components/checks/health-card";
import { VendorStatusCard } from "@/components/checks/vendor-status-card";
import { isEvaluationOutput } from "@/components/checks/evaluation-card";
import { isPassiveCheckType } from "@/lib/check-scheduling";
import {
  JsonAssertionResultCard,
  JSON_ASSERTION_RESULT_OUTPUT_KEY,
  BodyAssertionResultCard,
  HeaderAssertionResultCard,
  HEADER_ASSERTION_RESULT_OUTPUT_KEY,
  BODY_ASSERTION_RESULT_OUTPUT_KEY,
} from "@/components/checks/json-assertion-result-card";
import {
  ResponseTimeChart,
  formatMs,
} from "@/components/checks/response-time-chart";
import { AvailabilityTable } from "@/components/checks/availability-table";
import { DependenciesCard } from "@/components/checks/dependencies-card";
import { CheckScreenshotsCard } from "@/components/checks/check-screenshots-card";
import { RunNowButton } from "@/components/checks/run-now-button";
import { checkTypeCanCapture } from "@/lib/check-screenshots";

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

// Rows shown in the "Recent Incidents" card; the underlying query fetches more
// (chart bands and the stat total need the full list).
const RECENT_INCIDENTS_LIMIT = 10;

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

function formatDuration(ms: number): string {
  const seconds = Math.floor(ms / 1000);
  const minutes = Math.floor(seconds / 60);
  const hours = Math.floor(minutes / 60);
  const days = Math.floor(hours / 24);

  if (days > 0) return `${days}d ${hours % 24}h`;
  if (hours > 0) return `${hours}h ${minutes % 60}m`;
  if (minutes > 0) return `${minutes}m ${seconds % 60}s`;
  return `${seconds}s`;
}

function IncidentDuration({ incident }: { incident: IncidentDetail }) {
  const { t } = useTranslation("checks");
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    if (incident.state === "active" && !incident.resolvedAt) {
      const interval = setInterval(() => setNow(Date.now()), 1000);
      return () => clearInterval(interval);
    }
  }, [incident.state, incident.resolvedAt]);

  if (incident.startedAt && incident.resolvedAt) {
    return formatDuration(
      new Date(incident.resolvedAt).getTime() -
        new Date(incident.startedAt).getTime(),
    );
  }
  if (incident.startedAt) {
    return (
      formatDuration(now - new Date(incident.startedAt).getTime()) +
      " " +
      t("detail.ongoing")
    );
  }
  return "-";
}

function formatResultTime(iso: string): string {
  const d = new Date(iso);
  const now = new Date();
  const sameDay =
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate();
  return sameDay ? d.toLocaleTimeString() : d.toLocaleString();
}

/** Parse HH:MM:SS period string to milliseconds */
function parsePeriodMs(period?: string): number | undefined {
  if (!period) return undefined;
  const parts = period.split(":").map(Number);
  if (parts.length !== 3 || parts.some(isNaN)) return undefined;
  const [h, m, s] = parts;
  const ms = (h * 3600 + m * 60 + s) * 1000;
  return ms > 0 ? ms : undefined;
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
  const router = useRouter();
  const { user: authUser } = useAuth();
  const [disableDialogOpen, setDisableDialogOpen] = useState(false);
  const [resolveOnDisable, setResolveOnDisable] = useState(true);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [resetHistoryOpen, setResetHistoryOpen] = useState(false);
  const [publishOpen, setPublishOpen] = useState(publish === true);
  const [editingSlug, setEditingSlug] = useState(false);
  const [slugValue, setSlugValue] = useState("");
  const slugInputRef = useRef<HTMLInputElement>(null);

  const { data: check, isLoading, error, refetch } = useCheck(org, checkUid);

  const isDemoSession = useIsDemoSession();
  const { t: tOrg } = useTranslation(["org"]);
  const ownsThisCheck = canDemoEditCheck(
    isDemoSession,
    authUser?.uid,
    check?.createdBy,
  );

  // Absent on old servers and on caller-independent answers: editable.
  const editable = check?.canEdit !== false;

  const periodMs = useMemo(() => parsePeriodMs(check?.period), [check?.period]);

  // The address family the last probe actually used, and the one the check asks
  // for. Showing both is the point: "pinned to IPv6, resolved IPv6" is a
  // verified IPv6 path, while a check with no pin only ever tells you which
  // family it happened to land on — an IPv4 result is not evidence that IPv6
  // works. See the `ipVersion` option (spec 2026-08-09-02).
  const resolvedIpVersion =
    typeof check?.lastResult?.output?.[IP_VERSION_OUTPUT_KEY] === "string"
      ? (check.lastResult.output[IP_VERSION_OUTPUT_KEY] as string)
      : null;
  const ipFallbackRaw = check?.lastResult?.output?.[IP_FALLBACK_OUTPUT_KEY];
  const ipFallback =
    ipFallbackRaw && typeof ipFallbackRaw === "object"
      ? (ipFallbackRaw as {
          failed?: string;
          reason?: string;
          after_ms?: number;
        })
      : null;
  const pinnedIpVersionRaw = check?.config?.[IP_VERSION_CONFIG_KEY];
  const pinnedIpVersion =
    typeof pinnedIpVersionRaw === "string" &&
    pinnedIpVersionRaw !== "" &&
    pinnedIpVersionRaw !== "auto"
      ? pinnedIpVersionRaw
      : null;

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
      with: "durationMs,region",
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
    <div
      className="mt-3 rounded-md border bg-muted/30 px-3 py-2 text-sm"
      data-testid="results-duration-stats"
    >
      <p className="mb-2 text-xs text-muted-foreground">
        {t("checks:detail.results.stats.window", {
          period: t(
            `checks:detail.results.stats.windowPeriod.${graphTimeRange}`,
          ),
        })}
        {" · "}
        <span data-testid="results-duration-stats-scope">
          {effectiveRegion
            ? t("checks:detail.results.stats.scopeRegion", {
                region: regionDisplayLabel(
                  regionsData?.regions,
                  effectiveRegion,
                ),
              })
            : t("checks:detail.results.stats.scopeAll", {
                count: observedRegions.length,
              })}
        </span>
      </p>
      <dl className="grid grid-cols-3 gap-x-4 gap-y-2 sm:grid-cols-6">
        {[
          ["min", formatMs(durationStats.min)],
          [
            "avg",
            `${durationStats.isEstimate ? "~" : ""}${formatMs(durationStats.avg)}`,
          ],
          ["max", formatMs(durationStats.max)],
          [
            "p95",
            `${durationStats.isEstimate ? "~" : ""}${formatMs(durationStats.p95)}`,
          ],
          [
            "p50",
            durationStats.p50 == null
              ? "–"
              : `${durationStats.isEstimate ? "~" : ""}${formatMs(durationStats.p50)}`,
          ],
          ["samples", String(durationStats.count)],
        ].map(([key, value]) => (
          <div key={key}>
            <dt className="text-xs text-muted-foreground">
              {t(`checks:detail.results.stats.${key}`)}
            </dt>
            <dd
              className="font-medium"
              data-testid={`results-duration-stat-${key}`}
            >
              {value}
              {key === "avg" && durationTrend ? (
                <span
                  data-testid="results-duration-trend"
                  data-direction={durationTrend.direction}
                  className={`ml-1 text-xs font-normal ${
                    durationTrend.direction === "up"
                      ? "text-red-500"
                      : durationTrend.direction === "down"
                        ? "text-green-500"
                        : "text-muted-foreground"
                  }`}
                >
                  {durationTrend.direction === "flat"
                    ? t("checks:detail.results.stats.trendFlat")
                    : t("checks:detail.results.stats.trend", {
                        percent: `${durationTrend.percent > 0 ? "+" : ""}${durationTrend.percent}`,
                      })}
                </span>
              ) : null}
            </dd>
          </div>
        ))}
      </dl>
    </div>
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
    with: isPassiveCheck ? "durationMs,region,output" : "durationMs,region",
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

  const deleteCheck = useDeleteCheck(org);
  const cloneCheck = useCloneCheck(org);
  const updateCheck = useUpdateCheck(org, checkUid);

  const startEditingSlug = () => {
    setSlugValue(check?.slug || "");
    setEditingSlug(true);
    setTimeout(() => {
      slugInputRef.current?.focus();
      slugInputRef.current?.select();
    }, 0);
  };

  const saveSlug = async () => {
    const trimmed = slugValue.trim();
    if (trimmed === (check?.slug || "")) {
      setEditingSlug(false);
      return;
    }
    try {
      await updateCheck.mutateAsync({ slug: trimmed });
      toast.success(t("checks:detail.toast.slugUpdated"));
      setEditingSlug(false);
      navigate({
        to: "/orgs/$org/checks/$checkUid",
        params: { org, checkUid: trimmed },
        search: {
          graphPeriod: undefined,
          graphFull: undefined,
          region: undefined,
          graphFrom: undefined,
          graphTo: undefined,
          graphSelected: undefined,
        },
        replace: true,
      });
    } catch {
      toast.error(t("checks:detail.toast.slugUpdateFailed"));
    }
  };

  const cancelEditingSlug = () => {
    setEditingSlug(false);
    setSlugValue(check?.slug || "");
  };

  const handleDelete = async () => {
    try {
      await deleteCheck.mutateAsync(checkUid);
      toast.success(t("checks:toast.deleted"));
      navigate({ to: "/orgs/$org/checks", params: { org } });
    } catch {
      toast.error(t("checks:detail.toast.deleteFailed"));
    }
  };

  const handleClone = async () => {
    try {
      const newCheck = await cloneCheck.mutateAsync(checkUid);
      toast.success(t("checks:detail.cloned") ?? "Check cloned");
      navigate({
        to: "/orgs/$org/checks/$checkUid/edit",
        params: { org, checkUid: newCheck.uid! },
      });
    } catch {
      toast.error(t("checks:detail.cloneFailed") ?? "Failed to clone check");
    }
  };

  const handleCopyLink = async () => {
    if (!check) return;
    const href = router.buildLocation({
      to: "/orgs/$org/checks/$checkUid",
      params: { org, checkUid: check.slug || check.uid! },
    }).href;
    try {
      await navigator.clipboard.writeText(
        new URL(href, window.location.origin).toString(),
      );
      toast.success(t("checks:detail.linkCopied"));
    } catch {
      toast.error(t("checks:detail.copyLinkFailed"));
    }
  };

  const handleCopyCurl = async () => {
    if (!check) return;
    const config = check.config ?? {};
    const privateKeys = check.configPrivateKeys ?? [];
    try {
      await navigator.clipboard.writeText(
        buildCurlCommand(config, privateKeys),
      );
      toast.success(
        curlCommandHasPlaceholders(config, privateKeys)
          ? t("checks:detail.curlCopiedPlaceholders")
          : t("checks:detail.curlCopied"),
      );
    } catch {
      toast.error(t("checks:detail.copyCurlFailed"));
    }
  };

  const { data: activeIncidents, isLoading: activeIncidentsLoading } =
    useIncidents(org, {
      checkUid: check?.uid,
      state: "active",
      size: 100,
      enabled: !!check?.uid,
    });
  const openIncidentCount = activeIncidents?.data?.length ?? 0;
  // Until the open-incident count is known, a click on "Disable" cannot tell
  // whether to ask about resolving them: it would disable the check straight
  // away and leave its incidents open. Hold the button until it is known (a
  // failed fetch ends the loading state, and the plain disable is used).
  const disableAwaitsIncidents = !!check?.enabled && activeIncidentsLoading;

  // Disabling a check with open incidents asks whether to close them too:
  // a disabled check has no jobs, so nothing else ever would.
  const handleDisableClick = () => {
    if (check?.enabled && openIncidentCount > 0) {
      setResolveOnDisable(true);
      setDisableDialogOpen(true);
      return;
    }
    handleToggleEnabled();
  };

  const handleToggleEnabled = async (resolveOpenIncidents?: boolean) => {
    if (!check) return;
    const next = !check.enabled;
    try {
      await updateCheck.mutateAsync({
        enabled: next,
        ...(resolveOpenIncidents ? { resolveOpenIncidents: true } : {}),
      });
      toast.success(
        next
          ? (t("checks:detail.enableToast") ?? "Check enabled")
          : (t("checks:detail.disableToast") ?? "Check disabled"),
      );
    } catch {
      toast.error(t("checks:detail.toggleFailed") ?? "Failed to update check");
    }
  };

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

  const headerStatus = check.status ?? check.lastResult?.status;
  const checkDisplayName =
    check.name || check.slug || check.uid?.slice(0, 8) || "";
  const headerTarget = checkTargetOf(check.config);
  const headerTargetIsUrl = headerTarget
    ? /^https?:\/\//i.test(headerTarget)
    : false;
  const headerPeriodMs = parsePeriodMs(check.period);
  const headerLastResultAt = lastRealResultAt(check);
  const flapSummary = flappingSummaryParams(check);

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
      <div className="flex flex-col gap-3" data-testid="check-detail-header">
        <div className="flex flex-wrap items-start gap-3">
          <div className="min-w-0 flex-1 basis-64">
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
              <h1
                className="text-xl font-semibold tracking-tight sm:text-2xl min-w-0 max-w-full truncate"
                data-testid="check-detail-title"
              >
                {checkDisplayName}
              </h1>
              {check.enabled === false ? (
                <Badge
                  variant="secondary"
                  className="shrink-0"
                  data-testid="check-disabled-badge"
                >
                  {t("checks:detail.disabled")}
                </Badge>
              ) : (
                <StatusBadge status={headerStatus} className="shrink-0" />
              )}
              <CheckTypeBadge type={check.type} withIcon className="shrink-0" />
              {check.uid && <SloCoverageChip org={org} checkUid={check.uid} />}
              {isPendingFirstRun && (
                <Badge
                  variant="outline"
                  className="hidden shrink-0 gap-1 text-muted-foreground sm:inline-flex"
                  aria-live="polite"
                  data-testid="check-pending-first-run"
                >
                  <Loader2 className="h-3 w-3 animate-spin" />
                  {t("checks:detail.pendingFirstRun")}
                </Badge>
              )}
              {checkLiveError && (
                <Tooltip>
                  <TooltipTrigger asChild>
                    <Badge
                      variant="warning"
                      className="shrink-0 gap-1"
                      data-testid="check-live-error-badge"
                      aria-live="polite"
                    >
                      <AlertTriangle className="h-3 w-3" />
                      {t("checks:detail.liveUnavailable")}
                    </Badge>
                  </TooltipTrigger>
                  <TooltipContent>
                    {t("checks:detail.liveUnavailableTooltip", {
                      title: checkLiveError.title,
                    })}
                  </TooltipContent>
                </Tooltip>
              )}
            </div>
            <div
              className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-muted-foreground"
              data-testid="check-detail-meta"
            >
              {headerTarget && (
                <span
                  className="inline-flex min-w-0 max-w-full items-center gap-1.5"
                  data-testid="check-meta-target"
                >
                  {headerTargetIsUrl ? (
                    <a
                      href={headerTarget}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="inline-flex min-w-0 items-center gap-1 hover:text-foreground hover:underline"
                    >
                      <span className="truncate">{headerTarget}</span>
                      <ExternalLink
                        className="h-3.5 w-3.5 shrink-0"
                        aria-hidden="true"
                      />
                    </a>
                  ) : (
                    <span className="truncate">{headerTarget}</span>
                  )}
                </span>
              )}
              {headerPeriodMs != null && (
                <span
                  className="hidden items-center gap-1.5 md:inline-flex"
                  data-testid="check-meta-interval"
                >
                  <Timer className="h-3.5 w-3.5" aria-hidden="true" />
                  {t("checks:detail.every", {
                    period: formatDurationCoarse(headerPeriodMs),
                  })}
                </span>
              )}
              {check.regions && (
                <span
                  className="inline-flex items-center gap-1.5"
                  data-testid="check-meta-regions"
                >
                  <MapPin className="h-3.5 w-3.5" aria-hidden="true" />
                  {check.regions.length === 0
                    ? t("checks:detail.allRegions")
                    : t("checks:detail.regionCount", {
                        count: check.regions.length,
                      })}
                </span>
              )}
              {!isPendingFirstRun && headerLastResultAt && (
                <span
                  className="inline-flex items-center gap-1.5"
                  data-testid="check-meta-last-check"
                >
                  <Clock className="h-3.5 w-3.5" aria-hidden="true" />
                  <Trans
                    t={t}
                    i18nKey="checks:detail.checkedAgo"
                    components={{ time: <TimeAgo date={headerLastResultAt} /> }}
                  />
                </span>
              )}
              {check.slug && !editingSlug && (
                <div className="hidden md:flex items-center gap-1">
                  <Link
                    to="/orgs/$org/checks/$checkUid"
                    params={{ org, checkUid: check.slug }}
                    search={{
                      graphPeriod: undefined,
                      graphFull: undefined,
                      region: undefined,
                      graphFrom: undefined,
                      graphTo: undefined,
                      graphSelected: undefined,
                    }}
                    className="inline-flex items-center gap-1 rounded-md bg-muted px-2 py-0.5 text-xs font-mono text-muted-foreground hover:text-foreground transition-colors"
                  >
                    <Hash className="h-3 w-3" aria-hidden="true" />
                    {check.slug}
                  </Link>
                  <button
                    type="button"
                    onClick={startEditingSlug}
                    data-testid="check-slug-edit-button"
                    className="text-muted-foreground hover:text-foreground p-0.5 rounded"
                  >
                    <Pencil className="h-3 w-3" />
                  </button>
                </div>
              )}
              {editingSlug && (
                <div className="hidden md:flex items-center gap-1">
                  <Hash className="h-3 w-3" aria-hidden="true" />
                  <input
                    ref={slugInputRef}
                    data-testid="check-slug-inline-input"
                    value={slugValue}
                    onChange={(e) => setSlugValue(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter") saveSlug();
                      if (e.key === "Escape") cancelEditingSlug();
                    }}
                    className="h-6 rounded border bg-background px-1.5 text-xs font-mono focus:outline-none focus:ring-1 focus:ring-ring"
                    disabled={updateCheck.isPending}
                  />
                  <button
                    type="button"
                    onClick={saveSlug}
                    data-testid="check-slug-save-button"
                    disabled={updateCheck.isPending}
                    className="text-muted-foreground hover:text-green-500 p-0.5 rounded"
                  >
                    {updateCheck.isPending ? (
                      <Loader2 className="h-3 w-3 animate-spin" />
                    ) : (
                      <CheckIcon className="h-3 w-3" />
                    )}
                  </button>
                  <button
                    type="button"
                    onClick={cancelEditingSlug}
                    disabled={updateCheck.isPending}
                    className="text-muted-foreground hover:text-red-500 p-0.5 rounded"
                  >
                    <X className="h-3 w-3" />
                  </button>
                </div>
              )}
              {check.uid && checkUid !== check.uid && (
                <div className="hidden md:flex items-center gap-1">
                  <Link
                    to="/orgs/$org/checks/$checkUid"
                    params={{ org, checkUid: check.uid }}
                    search={{
                      graphPeriod: undefined,
                      graphFull: undefined,
                      region: undefined,
                      graphFrom: undefined,
                      graphTo: undefined,
                      graphSelected: undefined,
                    }}
                    className="inline-flex items-center gap-1 rounded-md bg-muted px-2 py-0.5 text-xs font-mono text-muted-foreground hover:text-foreground transition-colors"
                  >
                    {t("detail.uidShort", { uid: check.uid.slice(0, 8) })}
                  </Link>
                </div>
              )}
            </div>
          </div>
          <div className="flex shrink-0 items-center gap-2">
            {check.enabled && <RunNowButton org={org} checkUid={checkUid} />}
            {editable && (
            <Button
              variant="outline"
              size="icon"
              className="md:h-9 md:w-auto md:px-4 md:py-2"
              aria-label={
                check.enabled
                  ? (t("checks:detail.disable") ?? "Disable")
                  : (t("checks:detail.enable") ?? "Enable")
              }
              disabled={updateCheck.isPending || disableAwaitsIncidents}
              onClick={handleDisableClick}
              data-testid="check-toggle-enabled"
            >
              <Power className="h-4 w-4 md:mr-2" />
              <span
                className="hidden md:inline"
                data-testid="check-toggle-enabled-label"
              >
                {check.enabled
                  ? t("checks:detail.disable")
                  : t("checks:detail.enable")}
              </span>
            </Button>
            )}
            <AlertDialog
              open={disableDialogOpen}
              onOpenChange={setDisableDialogOpen}
            >
              <AlertDialogContent data-testid="disable-check-dialog">
                <AlertDialogHeader>
                  <AlertDialogTitle>
                    {t("checks:detail.disableDialog.title")}
                  </AlertDialogTitle>
                  <AlertDialogDescription>
                    {t("checks:detail.disableDialog.description", {
                      count: openIncidentCount,
                    })}
                  </AlertDialogDescription>
                </AlertDialogHeader>
                <div className="flex items-center gap-2">
                  <Checkbox
                    id="disable-resolve-incidents"
                    checked={resolveOnDisable}
                    onCheckedChange={(v) => setResolveOnDisable(v === true)}
                    data-testid="disable-check-resolve-checkbox"
                  />
                  <Label htmlFor="disable-resolve-incidents">
                    {t("checks:detail.disableDialog.resolve", {
                      count: openIncidentCount,
                    })}
                  </Label>
                </div>
                <AlertDialogFooter>
                  <AlertDialogCancel data-testid="disable-check-cancel">
                    {t("common:cancel")}
                  </AlertDialogCancel>
                  <AlertDialogAction
                    onClick={() => handleToggleEnabled(resolveOnDisable)}
                    data-testid="disable-check-confirm"
                  >
                    {t("checks:detail.disable")}
                  </AlertDialogAction>
                </AlertDialogFooter>
              </AlertDialogContent>
            </AlertDialog>
            {/* A viewer edits only the checks a team gives them the edit right
                on (spec 2026-12-08-03): the server says which, in canEdit. */}
            {editable && (
            <Button
              asChild
              variant="default"
              size="icon"
              className="md:h-9 md:w-auto md:px-4 md:py-2"
              aria-label={t("checks:edit")}
              data-testid="check-edit-button"
            >
              <Link
                to="/orgs/$org/checks/$checkUid/edit"
                params={{ org, checkUid }}
              >
                <Pencil className="h-4 w-4 md:mr-2" />
                <span
                  className="hidden md:inline"
                  data-testid="check-edit-label"
                >
                  {t("checks:edit")}
                </span>
              </Link>
            </Button>
            )}
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button
                  variant="outline"
                  size="icon"
                  aria-label={t("checks:detail.moreActions")}
                  data-testid="check-more-actions"
                >
                  <Ellipsis className="h-4 w-4" />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                <DropdownMenuItem
                  disabled={cloneCheck.isPending}
                  onSelect={handleClone}
                  data-testid="check-clone-menu-item"
                >
                  <Copy className="mr-2 h-4 w-4" />
                  {t("checks:detail.clone")}
                </DropdownMenuItem>
                {/*
                  Opens a dialog rather than navigating straight to the
                  CREATE-a-page form: for an operator who already has a status
                  page, that navigation answered "add this check to my page"
                  by offering a second page (spec 2026-09-16-11).
                */}
                <DropdownMenuItem
                  onSelect={() => setPublishOpen(true)}
                  data-testid="publish-status-page-link"
                >
                  <Globe className="mr-2 h-4 w-4" />
                  {t("checks:detail.publishOnStatusPage")}
                </DropdownMenuItem>
                <DropdownMenuItem asChild>
                  <Link
                    to="/orgs/$org/checks/$checkUid/badges"
                    params={{ org, checkUid }}
                    search={{}}
                  >
                    <BadgeCheck className="mr-2 h-4 w-4" />
                    {t("checks:detail.badges")}
                  </Link>
                </DropdownMenuItem>
                <DropdownMenuItem asChild>
                  <Link
                    to="/orgs/$org/checks/$checkUid/history"
                    params={{ org, checkUid }}
                    search={{}}
                    data-testid="check-history-link"
                  >
                    <History className="mr-2 h-4 w-4" />
                    {t("checks:history.menuItem")}
                  </Link>
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={handleCopyLink}>
                  <Link2 className="mr-2 h-4 w-4" />
                  {t("checks:detail.copyLink")}
                </DropdownMenuItem>
                {check.type === "http" && (
                  <DropdownMenuItem
                    onSelect={handleCopyCurl}
                    data-testid="check-copy-curl"
                  >
                    <Terminal className="mr-2 h-4 w-4" />
                    {t("checks:detail.copyCurl")}
                  </DropdownMenuItem>
                )}
                {/* Deep link into the docs section for *this* check's type. */}
                <DropdownMenuItem asChild>
                  <a
                    href={docsHrefForType(check.type)}
                    target="_blank"
                    rel="noopener"
                    data-testid="docs-link"
                  >
                    <BookOpen className="mr-2 h-4 w-4" />
                    {t("checks:detail.typeDocs", {
                      type: translatedCheckTypeLabel(t, check.type),
                    })}
                  </a>
                </DropdownMenuItem>
                <DropdownMenuSeparator />
                {/* Org admins only, as the server enforces (issue #1211). */}
                {authUser?.isAdmin && !isDemoSession && (
                  <DropdownMenuItem
                    className="text-destructive focus:text-destructive"
                    onSelect={() => setResetHistoryOpen(true)}
                    data-testid="check-reset-history-item"
                  >
                    <Eraser className="mr-2 h-4 w-4" />
                    {t("checks:resetHistory.menuItem")}
                  </DropdownMenuItem>
                )}
                {editable && (
                <DropdownMenuItem
                  className="text-destructive focus:text-destructive"
                  onSelect={() => setDeleteOpen(true)}
                  data-testid="check-delete-item"
                >
                  <Trash2 className="mr-2 h-4 w-4" />
                  {t("checks:detail.deleteCheck")}
                </DropdownMenuItem>
                )}
              </DropdownMenuContent>
            </DropdownMenu>

            <ResetHistoryDialog
              org={org}
              checkUid={checkUid}
              open={resetHistoryOpen}
              onOpenChange={setResetHistoryOpen}
            />

            {/* Triggerless, controlled delete dialog */}
            <AlertDialog open={deleteOpen} onOpenChange={setDeleteOpen}>
              <AlertDialogContent data-testid="delete-check-dialog">
                <AlertDialogHeader>
                  <AlertDialogTitle data-testid="delete-check-dialog-title">
                    {t("checks:detail.deleteTitle")}
                  </AlertDialogTitle>
                  <AlertDialogDescription>
                    {t("checks:detail.deleteDescription")}
                  </AlertDialogDescription>
                </AlertDialogHeader>
                <AlertDialogFooter>
                  <AlertDialogCancel>{t("common:cancel")}</AlertDialogCancel>
                  <AlertDialogAction
                    onClick={handleDelete}
                    variant="destructive"
                  >
                    {deleteCheck.isPending ? (
                      <>
                        <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                        {t("checks:detail.deleting")}
                      </>
                    ) : (
                      t("checks:detail.delete")
                    )}
                  </AlertDialogAction>
                </AlertDialogFooter>
              </AlertDialogContent>
            </AlertDialog>

            {/* Triggerless, controlled publish dialog — also opened by the
              `?publish=true` deep link from the post-create line. */}
            <PublishOnStatusPageDialog
              org={org}
              check={check}
              open={publishOpen}
              onOpenChange={setPublishOpen}
            />
          </div>
        </div>
      </div>

      {created === true && (
        <CheckPublicationHint
          org={org}
          check={check}
          onPublish={() => setPublishOpen(true)}
        />
      )}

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
      <CheckRegionOutageBanner check={check} regions={regionsData?.regions} />

      {/* Regional issue (spec 2026-09-25-10): some, but fewer than the
          quorum, of the check's regions are failing. The status reads
          `warning` and no incident opens; this says which regions and why. */}
      <CheckRegionalIssueBanner check={check} regions={regionsData?.regions} />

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
              regions={regionsData?.regions}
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
                <StatusBadge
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
            <RegionFreshnessList check={check} regions={regionsData?.regions} />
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

        <Card>
          <CardHeader>
            <CardTitle>{t("checks:detail.lastResult")}</CardTitle>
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
      </div>

      {checkTypeCanCapture(check.type) && (
        <CheckScreenshotsCard
          org={org}
          checkUid={checkUid}
          checkType={check.type ?? ""}
          screenshotEnabled={
            check.config?.screenshot === true ||
            check.config?.screenshot === "true"
          }
        />
      )}

      {check.type === "ssl" && (
        <SslChainCard
          output={
            check.lastResult?.output as Record<string, unknown> | undefined
          }
        />
      )}

      {check.type === "docker" && (
        <DockerRestartLoopCard
          output={
            check.lastResult?.output as Record<string, unknown> | undefined
          }
        />
      )}

      {check.type === "dns" && (
        <DnsChangesCard
          org={org}
          checkUid={checkUid}
          config={check.config}
          output={
            check.lastResult?.output as Record<string, unknown> | undefined
          }
          canEdit={ownsThisCheck}
        />
      )}

      {check.type === "dnsbl" && (
        <DnsblCard
          output={
            check.lastResult?.output as Record<string, unknown> | undefined
          }
        />
      )}

      {check.type === "health" && (
        <HealthCard
          org={org}
          checkUid={checkUid}
          output={
            check.lastResult?.output as Record<string, unknown> | undefined
          }
        />
      )}

      {check.type === "vendor-status" && (
        <VendorStatusCard
          output={
            check.lastResult?.output as Record<string, unknown> | undefined
          }
        />
      )}

      {check.type === "crawl" && (
        <CrawlCard
          org={org}
          checkUid={checkUid}
          output={
            check.lastResult?.output as Record<string, unknown> | undefined
          }
          canCancel={ownsThisCheck}
        />
      )}

      {check.type === "http" && (
        <JsonAssertionResultCard
          output={
            check.lastResult?.output as Record<string, unknown> | undefined
          }
        />
      )}

      {check.type === "http" && (
        <HeaderAssertionResultCard
          output={
            check.lastResult?.output as Record<string, unknown> | undefined
          }
        />
      )}

      {check.type === "http" && (
        <BodyAssertionResultCard
          output={
            check.lastResult?.output as Record<string, unknown> | undefined
          }
        />
      )}

      <DependenciesCard org={org} checkUid={checkUid} />

      <Card>
        <CardHeader className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between space-y-0">
          <div>
            <CardTitle>{t("checks:detail.recentResults")}</CardTitle>
            <CardDescription>
              {t("checks:detail.recentResultsDescription")}
            </CardDescription>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button
              variant={resultStatus === "down" ? "destructive" : "outline"}
              size="sm"
              onClick={toggleFailuresOnly}
              className="px-2 text-xs"
              aria-pressed={resultStatus === "down"}
              data-testid="results-failures-filter"
            >
              {t("checks:detail.results.filterFailures")}
            </Button>
            {observedRegions.length > 1 && (
              <div
                className="flex flex-wrap items-center gap-1"
                data-testid="results-region-filter"
              >
                <Button
                  variant={effectiveRegion === undefined ? "default" : "outline"}
                  size="sm"
                  onClick={() => setRegion(undefined)}
                  className="px-2 text-xs"
                >
                  {t("checks:detail.results.filterAll")}
                </Button>
                {observedRegions.map((slug) => (
                  <Button
                    key={slug}
                    variant={effectiveRegion === slug ? "default" : "outline"}
                    size="sm"
                    onClick={() => setRegion(slug)}
                    className="px-2 text-xs"
                    data-testid={`results-region-chip-${slug}`}
                  >
                    {regionDisplayLabel(regionsData?.regions, slug)}
                  </Button>
                ))}
              </div>
            )}
          </div>
        </CardHeader>
        <CardContent className="space-y-4">
          {archiveHint?.kind === "available" && !showArchived && (
            <Button
              variant="outline"
              size="sm"
              onClick={() => setArchivedShownFor(archiveWindowKey)}
              data-testid="show-archived-results"
            >
              {t("checks:detail.archivedShow", { total: archiveHint.total })}
            </Button>
          )}
          {archiveHint?.kind === "tooMany" && (
            <p
              className="text-sm text-muted-foreground"
              data-testid="archived-results-too-many"
            >
              {t("checks:detail.archivedTooMany", {
                total: archiveHint.total,
                limit: ARCHIVE_MAX_RESULTS,
              })}
            </p>
          )}
          {(archiveHint?.kind === "none" || archivedProbeEmpty) && (
            <p
              className="text-sm text-muted-foreground"
              data-testid="archived-results-none"
            >
              {t("checks:detail.archivedNone")}
            </p>
          )}
          {tableRows && tableRows.length > 0 ? (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t("checks:detail.results.time")}</TableHead>
                  <TableHead>{t("checks:detail.results.status")}</TableHead>
                  <TableHead>{t("checks:detail.results.duration")}</TableHead>
                  <TableHead>{t("checks:detail.results.region")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {tableRows.map((result) => {
                  // `output` is only requested for passive checks, so this is
                  // always false elsewhere — no other type can be badged by
                  // accident (spec 2026-09-02-04).
                  const isEvaluationRow =
                    isPassiveCheck && isEvaluationOutput(result.output);

                  return (
                    <TableRow
                      key={result.uid}
                      className={
                        result.uid ? "cursor-pointer hover:bg-muted/50" : ""
                      }
                      data-testid={`result-row-${result.uid}`}
                      onClick={() => {
                        if (!result.uid) return;
                        navigate({
                          to: "/orgs/$org/checks/$checkUid/results/$resultUid",
                          params: { org, checkUid, resultUid: result.uid },
                          search: { region: effectiveRegion },
                        });
                      }}
                    >
                      <TableCell
                        className={cn(
                          "text-sm",
                          isEvaluationRow && "text-muted-foreground",
                        )}
                      >
                        {result.periodStart
                          ? formatResultTime(result.periodStart)
                          : "-"}
                      </TableCell>
                      <TableCell>
                        {/* Wraps rather than truncates on a narrow screen: the
                            badge sits under the status badge instead of forcing
                            a horizontal scroll. */}
                        <div className="flex flex-wrap items-center gap-1">
                          <StatusBadge status={result.status} />
                          {isEvaluationRow && (
                            <Tooltip>
                              <TooltipTrigger asChild>
                                <Badge
                                  variant="outline"
                                  className="text-muted-foreground"
                                  data-testid={`result-evaluation-badge-${result.uid}`}
                                >
                                  {t("checks:detail.results.evaluationBadge")}
                                </Badge>
                              </TooltipTrigger>
                              <TooltipContent>
                                {t("checks:detail.results.evaluationTooltip")}
                              </TooltipContent>
                            </Tooltip>
                          )}
                        </div>
                      </TableCell>
                      <TableCell className="text-sm">
                        {result.durationMs !== undefined
                          ? `${Math.round(result.durationMs)}ms`
                          : "-"}
                      </TableCell>
                      <TableCell
                        className="text-sm"
                        data-testid="result-region-cell"
                      >
                        {result.region
                          ? (() => {
                              const slug = result.region;
                              return (
                                // A real <button> styled with badgeVariants (not
                                // <Badge>, which renders a plain <div> with no
                                // asChild/Slot support) — keeps the Badge look
                                // while being a genuine interactive element, with
                                // a hover/focus affordance signaling it's clickable.
                                <button
                                  type="button"
                                  className={cn(
                                    badgeVariants({ variant: "outline" }),
                                    "cursor-pointer transition-colors hover:bg-accent hover:text-accent-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                                  )}
                                  data-testid={`result-region-badge-${result.uid}`}
                                  data-region={slug}
                                  onClick={(e) => {
                                    e.stopPropagation();
                                    setRegion(slug);
                                  }}
                                >
                                  {regionDisplayLabel(
                                    regionsData?.regions,
                                    slug,
                                  )}
                                </button>
                              );
                            })()
                          : "-"}
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          ) : (
            <p
              className="text-center py-6 text-muted-foreground"
              data-testid="results-empty"
            >
              {resultStatus === "down"
                ? t("checks:detail.results.noFailures")
                : t("checks:detail.noResultsAvailable")}
            </p>
          )}
        </CardContent>
      </Card>

      {incidents?.data && incidents.data.length > 0 && (
        <Card data-testid="recent-incidents-card">
          <CardHeader>
            <CardTitle>{t("checks:detail.recentIncidents")}</CardTitle>
            <CardDescription>
              {t("checks:detail.recentIncidentsDescription")}
            </CardDescription>
          </CardHeader>
          <CardContent>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t("checks:detail.incidents.id")}</TableHead>
                  <TableHead>{t("checks:detail.incidents.started")}</TableHead>
                  <TableHead>{t("checks:detail.incidents.state")}</TableHead>
                  <TableHead>{t("checks:detail.incidents.duration")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {[...incidents.data]
                  .sort(
                    (a, b) =>
                      new Date(b.startedAt ?? 0).getTime() -
                      new Date(a.startedAt ?? 0).getTime(),
                  )
                  .slice(0, RECENT_INCIDENTS_LIMIT)
                  .map((incident) => (
                    <TableRow
                      key={incident.uid}
                      className={cn(
                        "transition-colors",
                        incidentRowClass(incident.state, incident.kind),
                        incident.uid && "cursor-pointer",
                      )}
                      data-testid={`incident-row-${incident.uid}`}
                      onClick={() => {
                        if (!incident.uid) return;
                        navigate({
                          to: "/orgs/$org/incidents/$incidentUid",
                          params: { org, incidentUid: incident.uid },
                        });
                      }}
                    >
                      <TableCell className="text-sm">
                        {incident.number && incident.uid ? (
                          <Link
                            to="/orgs/$org/incidents/$incidentUid"
                            params={{ org, incidentUid: incident.uid }}
                            onClick={(e) => e.stopPropagation()}
                            className="font-mono text-xs text-muted-foreground font-semibold px-1.5 py-0.5 rounded bg-muted shrink-0 hover:text-foreground transition-colors"
                            data-testid="incident-number"
                          >
                            #{incident.number}
                          </Link>
                        ) : (
                          "-"
                        )}
                      </TableCell>
                      <TableCell className="text-sm">
                        {incident.startedAt
                          ? formatResultTime(incident.startedAt)
                          : "-"}
                      </TableCell>
                      <TableCell>
                        <div className="flex flex-wrap items-center gap-1">
                          <IncidentKindChip
                            kind={incident.kind}
                            state={incident.state}
                          />
                          <Badge
                            variant={
                              incident.state === "active"
                                ? "outline"
                                : "secondary"
                            }
                            className={cn(
                              incident.state === "active" &&
                                incidentKindTextClass(incident.kind),
                            )}
                            data-testid="incident-state"
                          >
                            {incidentStateLabel(t, incident.state)}
                          </Badge>
                          {incident.source === "declared" && (
                            <Badge
                              variant="outline"
                              className="text-xs"
                              data-testid="incident-declared-badge"
                            >
                              {t("incidents:detail.declared")}
                            </Badge>
                          )}
                          {incident.pagingSuppressed && (
                            <Badge variant="outline" className="text-xs">
                              {t("incidents:rollup.rolledUpBadge")}
                            </Badge>
                          )}
                        </div>
                      </TableCell>
                      <TableCell className="text-sm">
                        <IncidentDuration incident={incident} />
                      </TableCell>
                    </TableRow>
                  ))}
              </TableBody>
            </Table>
            {incidents.data.length > RECENT_INCIDENTS_LIMIT && check?.uid && (
              <div className="mt-3 text-sm">
                <Link
                  to="/orgs/$org/incidents"
                  params={{ org }}
                  search={{
                    checkUid: check.uid,
                    state: "all",
                    showSuppressed: undefined,
                  }}
                  className="text-primary hover:underline"
                  data-testid="recent-incidents-view-all"
                >
                  {t("checks:detail.incidents.viewAll")}
                </Link>
              </div>
            )}
          </CardContent>
        </Card>
      )}
    </div>
  );
}
