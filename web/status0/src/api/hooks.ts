import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState } from "react";
import { ApiError, NetworkError, apiFetch } from "./client";
import type { ThemeSettings } from "../lib/theme-css";
// Relative, not the "@/" alias: that alias is a Vite resolve.alias
// (vite.config.ts), which `bun test` never sees — every existing test that
// reaches this file does so through an `import type` (erased before
// runtime), so nothing exercised this path until the include-URL unit test
// (hooks.test.ts) needed a REAL value from this module and hit it.
import { withKiosk } from "../lib/kiosk";
import {
  capToPageInterval,
  pageRefetchInterval,
} from "../lib/refresh-interval";
import type { LocalizedText, Translations } from "../lib/localized-text";

export interface ResourceCheckInfo {
  name?: string;
  type: string;
  status: string;
  // True when the check is inside an active maintenance window right now, so
  // the public page shows a "Scheduled Maintenance" badge instead of raw status.
  inMaintenance?: boolean;
  // RFC3339 instant the check entered its CURRENT status — how the TV board
  // says "down for 12m" rather than just "down". CHECK resources only: a group
  // rolls its status up from a count map with no timestamps, so the server
  // omits this rather than guessing, and the board omits the duration in turn.
  statusChangedAt?: string;
  /**
   * When the component was last actually measured — sent only when `status`
   * is "stale", so the row can say "No data, last checked 13:41" (spec
   * 2026-09-25-02). CHECK resources only.
   */
  lastResultAt?: string;
  /**
   * True when the check is switched off: `status` is then the last one it had,
   * not a live one. Absent otherwise. CHECK resources only.
   */
  disabled?: boolean;
}

// AvailabilityPoint is a single bucket: a day in daily mode, an hour in 24h
// mode. `time` (RFC3339 bucket start) is the authoritative anchor for hourly
// buckets; `date` is kept for back-compat.
export interface AvailabilityPoint {
  date: string;
  time?: string;
  availabilityPct: number;
  status: string;
  /**
   * How much of the bucket was actually measured, 0-100 (probes received ÷
   * probes expected). Absent when nothing was expected (spec 2026-09-25-02).
   */
  coveragePct?: number;
}

/** The shared availability vocabulary — mirrors uptimebar's Status* constants. */
export type AvailabilityStatus =
  | "up"
  | "degraded"
  | "down"
  | "noData"
  | "maintenance";

export interface ResponseTimePoint {
  time: string;
  durationP95?: number;
  status?: "up" | "down" | "timeout" | "error" | "created" | "running" | string;
  /**
   * Probe-ratio availability of the slice this point covers: 100 or 0 for a
   * single raw probe, the rollup's successful/total × 100 for an aggregated
   * one. Absent when the row carried no countable probe (a lifecycle marker, an
   * abandoned attempt) — no data is not 100%.
   */
  availabilityPct?: number;
  /** Counts behind availabilityPct, so the strip can say "59 / 60 probes up"
   * without doing availability math of its own. */
  totalChecks?: number;
  successfulChecks?: number;
  /** Probes of this slot that ran during planned maintenance, and how many of
   * them failed. Only set on a page that leaves maintenance out of its
   * availability, where totalChecks / successfulChecks no longer include them
   * (spec 2026-12-08-06). */
  maintenanceChecks?: number;
  maintenanceFailures?: number;
  /** The SERVER's classification of availabilityPct against the PAGE's
   * thresholds — the same classifier the availability bar above the chart uses.
   * Distinct from `status`, which is the probe's own outcome. */
  availabilityStatus?: AvailabilityStatus;
}

// ResponseTimeSeries is one region's response-time points for a resource.
// `region` is absent for results with no recorded region (NULL — legacy rows
// from before regions were tracked, or a check with a single implicit
// region).
export interface ResponseTimeSeries {
  region?: string;
  // Display label resolved by the backend; absent when the key has no
  // definition. Fall back to `region`.
  regionName?: string;
  regionEmoji?: string;
  points: ResponseTimePoint[];
}

export interface ResourceAvailabilityData {
  overallAvailabilityPct?: number;
  // dailyAvailability holds the per-bucket points; when bucketUnit is "hour"
  // these are 24 hourly buckets despite the legacy key name.
  dailyAvailability?: AvailabilityPoint[];
  // responseTimeSeries holds one series per region the check has reported
  // results from (spec 2026-08-14-04). Replaces the old flat
  // `responseTimeData: ResponseTimePoint[]` field.
  responseTimeSeries?: ResponseTimeSeries[];
  // period is the active history period ("24h"|"7d"|"30d"|"90d").
  period?: string;
  // bucketUnit is the granularity of each point: "day" or "hour".
  bucketUnit?: "day" | "hour" | string;
}

/**
 * Impact level an open incident declares on a component (spec 2026-12-03-03).
 * While set, it replaces the live status on the component list; uptime never
 * changes.
 */
export type ComponentImpact =
  | "operational"
  | "degraded_performance"
  | "partial_outage"
  | "major_outage";

/** One affected component of an incident, with its current impact. */
export interface PublicComponentImpact {
  resourceUid: string;
  name: string;
  impact: ComponentImpact;
  since: string;
}

/** One impact change an update made. */
export interface ComponentChange {
  resourceUid: string;
  name: string;
  from: ComponentImpact;
  to: ComponentImpact;
}

export interface StatusPageResource {
  uid: string;
  // At most one of checkUid / checkGroupUid is set. A group resource renders as
  // ONE component here — same shape as a check resource (name, status,
  // availability series, maintenance flag) — and never exposes its members.
  // An AGGREGATE resource (checks picked by labels or by hand, issue #1273)
  // carries NEITHER: it renders exactly like a group, under its public name,
  // with no response time chart. Never key or link anything on these two.
  checkUid?: string;
  checkGroupUid?: string;
  publicName?: string;
  explanation?: string;
  position: number;
  check?: ResourceCheckInfo;
  /** The impact an open incident declares; check.status stays the live value. */
  impact?: ComponentImpact;
  availability?: ResourceAvailabilityData;
  createdAt?: string;
}

export interface StatusPageSection {
  uid: string;
  name: string;
  slug: string;
  position: number;
  /**
   * Display settings: `columns` (1..3) is how many columns the rows use,
   * `collapsedByDefault` starts the section closed unless it is not operational.
   */
  settings?: { columns?: number; collapsedByDefault?: boolean };
  /** Server-computed live rollup of this section (public view payloads only). */
  status?: string;
  statusCounts?: StatusCounts;
  resources?: StatusPageResource[];
  createdAt?: string;
}

export interface StatusUpdatePublicResponse {
  uid: string;
  sectionUid?: string;
  checkUid?: string;
  incidentUid?: string;
  title: string;
  bodyMarkdown: string;
  /** Recipes of a machine-written update, rendered in the visitor's language. */
  titleI18n?: LocalizedText;
  bodyI18n?: LocalizedText;
  /** Hand-written title and body in other languages, keyed by language code. */
  translations?: Translations;
  linkUrl?: string;
  kind: string;
  publishedAt: string;
  /** Component impact changes this update made (publication updates only). */
  componentChanges?: ComponentChange[];
}

// StatusCounts tallies resources per overallStatus category (spec
// 2026-08-08-05). Only present on the public view payloads.
export interface StatusCounts {
  operational: number;
  degraded: number;
  /** Resources an open incident declares in partial outage. */
  partial?: number;
  down: number;
  maintenance: number;
  unknown: number;
}

/**
 * One customer-facing incident on a status page (spec 2026-08-19-08).
 *
 * This is the PUBLICATION, not the internal incident: every field here is
 * either operator-authored or templated from the page's own public resource
 * names. The server never puts probe output, error strings or internal
 * hostnames on this shape, and this client never asks for them.
 */
/**
 * One announced maintenance occurrence (spec 2026-11-27-06): in progress, or
 * starting within the next 7 days, on a resource this page shows.
 */
export interface PublicMaintenance {
  uid: string;
  title: string;
  /** Operator-authored plain text; render as text, never markdown. */
  description?: string;
  startsAt: string;
  endsAt: string;
  active: boolean;
  affectedResources: string[];
}

/**
 * The page's three maintenance blocks (spec 2026-12-01-03), built from the
 * windows published on this page. Each list may be empty.
 */
export interface PublicMaintenanceBlocks {
  /** In progress now. */
  ongoing: PublicMaintenance[];
  /** Each window's next occurrence within the page's upcoming horizon. */
  upcoming: PublicMaintenance[];
  /** Each window's last occurrence within the page's past horizon, newest first. */
  past: PublicMaintenance[];
}

export interface PublicIncident {
  uid: string;
  title: string;
  /** Recipe of a templated title; absent once a person retitled it. */
  titleI18n?: LocalizedText;
  /** Hand-written title in other languages, keyed by language code. */
  translations?: Translations;
  /** "investigating" | "identified" | "monitoring" | "resolved" */
  state: string;
  /** "minor" | "major" | "critical", or absent when the operator set none. */
  severity?: string;
  startedAt: string;
  resolvedAt?: string;
  /** Public display names of the page resources this incident covers. */
  affectedResources?: string[];
  /** Affected components and their current impact, worst first. */
  components?: PublicComponentImpact[];
  updates?: PublicIncidentUpdate[];
}

/** One append-only narrative entry on a public incident. */
export interface PublicIncidentUpdate {
  uid: string;
  kind: string;
  title: string;
  bodyMarkdown: string;
  titleI18n?: LocalizedText;
  bodyI18n?: LocalizedText;
  translations?: Translations;
  publishedAt: string;
  componentChanges?: ComponentChange[];
}

export interface StatusPage {
  uid: string;
  name: string;
  slug: string;
  description?: string;
  visibility: string;
  isDefault: boolean;
  enabled: boolean;
  showAvailability: boolean;
  showResponseTime: boolean;
  historyDays: number;
  historyPeriod: "24h" | "7d" | "30d" | "90d";
  language?: string;
  /** How often the public page refreshes, in seconds; 0 = off. */
  refreshIntervalSeconds?: number;
  /**
   * Operator-authored stylesheet, rendered by StatusPageView as a <style> text
   * child. Unlike the custom-domain fields it IS served on the public
   * endpoint — this page is its only consumer.
   */
  customCss?: string;
  /** Per-page display settings; status0 reads `theme`, `subscriptions`,
   * `recentUpdates` and `pastIncidents`. */
  settings?: {
    theme?: ThemeSettings;
    subscriptions?: { hidden?: boolean };
    recentUpdates?: { hidden?: boolean };
    pastIncidents?: { hidden?: boolean };
  };
  /**
   * Stable public path of the page's uploaded logo, e.g.
   * `/pub/status-page-assets/<file uid>`. Absent when the operator uploaded
   * none — the brand bar then falls back to the SolidPing mark.
   */
  logoUrl?: string;
  /** Same, for the favicon written into <link rel="icon">. */
  faviconUrl?: string;
  /** Owning organization's name. Public view endpoints only. */
  orgName?: string;
  /**
   * First-party `/pub/assets/<uid>` path of the org's logo; absent when the
   * org has none (or only an external-URL logo, which `img-src 'self'` would
   * block). The brand bar falls back to it after the page's own logo.
   */
  orgLogoUrl?: string;
  /**
   * RESOLVED white-label decision: true only when the org holds the
   * `whiteLabel` entitlement AND the page opted in. The server does the AND —
   * status0 never sees entitlements and must not try to reconstruct them.
   */
  hideBranding?: boolean;
  sections?: StatusPageSection[];
  recentUpdates?: StatusUpdatePublicResponse[];
  createdAt?: string;
  /**
   * Server-computed page-level rollup (spec 2026-08-08-05):
   * "operational" | "degraded" | "down" | "maintenance" | "unknown". Only
   * populated on the public view endpoints (usePublicStatusPage /
   * useDefaultStatusPage) — absent on admin listings.
   */
  overallStatus?: string;
  statusCounts?: StatusCounts;
  /**
   * Currently-open incident publications (spec 2026-08-19-08). Same population
   * rule as overallStatus: public view endpoints only.
   */
  activeIncidents?: PublicIncident[];
  /** Ongoing, upcoming and past maintenance published on this page. */
  maintenance?: PublicMaintenanceBlocks;
  /** @deprecated ongoing + upcoming of `maintenance`; kept for old servers. */
  upcomingMaintenance?: PublicMaintenance[];
  /**
   * PAGE-level uptime over `historyPeriod` (spec 2026-08-29-08): the mean of
   * the per-resource `availability.overallAvailabilityPct` values, resources
   * with no data excluded. Absent when the page hides availability or nothing
   * has reported.
   *
   * Gated behind the `availability` include section (spec 2026-09-22-07), so a
   * narrowed payload never carries it. Nothing in status0 reads it any more:
   * the TV board, its only consumer, now takes the same mean off the summary
   * endpoint instead (`StatusPageSummary.overallAvailabilityPct`, spec
   * 2026-09-22-08). Declared because the endpoint still returns it.
   */
  overallAvailabilityPct?: number;
  /**
   * Incident auto-publication settings. Operator-facing, echoed publicly so the
   * dashboard preview and the live page agree.
   */
  autoPublish?: boolean;
  autoPublishDelaySeconds?: number;
  autoResolve?: string;
  /**
   * The RESOLVED effective availability thresholds (never omitted by the
   * server, but optional here so an older cached payload cannot crash the
   * page). They are what the availability bar's colours already encode; the
   * response-time chart's availability strip needs them explicitly because it
   * merges several regions into one slot client-side and must classify the sum
   * itself.
   */
  availabilityThresholds?: AvailabilityThresholds;
}

/** Resolved page availability thresholds (defaults 99.9 / 99.0). */
export interface AvailabilityThresholds {
  thresholdUp: number;
  thresholdDegraded: number;
}

/**
 * Public incident history for a page — the resolved ones the live payload's
 * activeIncidents deliberately omits.
 */
/**
 * Options shared by the public read hooks, for the surfaces that need more
 * than the defaults — today that is TV mode (spec 2026-08-29-08), which polls
 * on its own cadence and may hold a kiosk token.
 *
 * The token is part of the QUERY KEY, not just the URL. Two different tokens
 * (or token vs none) can legitimately produce different answers for the same
 * page — one renders, the other 401s — so sharing a cache entry between them
 * would let a revoked screen keep showing a cached page.
 */
export interface PublicReadOptions {
  kioskToken?: string;
  refetchInterval?: number;
  /**
   * With an explicit `refetchInterval` (TV mode's adaptive cadence): never poll
   * more slowly than the page's own refresh interval (spec 2026-12-12-01).
   * Ignored without `refetchInterval`.
   */
  capToPageInterval?: boolean;
  include?: PublicPageInclude[];
  /**
   * Window of the `updates` section in days (`updatesDays=`). Only sent with
   * `include` containing `updates`; the server bounds it by the page's
   * historyDays. Absent means the server default (7 days).
   */
  updatesDays?: number;
  /**
   * Keep the previous result on screen while the key changes (a wider
   * `updatesDays`, say) instead of dropping back to `undefined`.
   */
  keepPrevious?: boolean;
  /**
   * Holds the query back until the caller has whatever it needs to justify the
   * request. ANDed with the hook's own org/slug guard rather than replacing it,
   * so passing `true` can never fire a request at an empty slug.
   *
   * Absent means enabled — every caller that predates this option keeps
   * behaving exactly as before.
   */
  enabled?: boolean;
  /**
   * Called as soon as a read's response has arrived, before React renders it.
   * The staged load uses it to start the later stages without waiting for the
   * first one's render.
   */
  onFetched?: () => void;
}

/**
 * The two optional, expensive sections a public page view can be narrowed to
 * (spec 2026-09-22-07). Mirrors the backend's `include` query tokens
 * (statuspages.ParseViewOptions) exactly, including the case.
 */
export type PublicPageInclude = "availability" | "responseTime" | "updates";

/**
 * Sorts and dedupes an `include` list into the canonical form used both for
 * the URL and for the query key — so `["responseTime", "availability"]` and
 * `["availability", "responseTime"]` hit the same cache entry, and a
 * duplicated token doesn't create a distinct one. `undefined` (the caller
 * didn't ask to narrow anything) stays `undefined`: that's what keeps the
 * URL untouched, which is the compatibility guarantee.
 */
function sortedInclude(
  include: PublicPageInclude[] | undefined,
): PublicPageInclude[] | undefined {
  if (include === undefined) return undefined;

  return Array.from(new Set(include)).sort();
}

/**
 * Appends `include=` to a path when the caller asked to narrow the payload.
 * Absent `include` (undefined) leaves the path byte-for-byte untouched — the
 * same default-preserves-today's-payload guarantee the backend documents.
 * An empty array yields `include=` with no value, deliberately requesting
 * neither optional section.
 */
export function withInclude(
  path: string,
  include: PublicPageInclude[] | undefined,
): string {
  const sorted = sortedInclude(include);
  if (sorted === undefined) return path;

  const separator = path.includes("?") ? "&" : "?";

  return `${path}${separator}include=${sorted.join(",")}`;
}

/**
 * Bounded retry policy for public reads: exactly one retry, and only for
 * transient failures (5xx, timeout, dropped connection). Client errors — a
 * 404, a locked page's 401 — are answers, not accidents: retrying them just
 * delays the correct screen (not-found, unlock form) by another round trip.
 *
 * Without a bound React Query defaults to three retries with backoff, which
 * keeps a hard 500 behind a spinner for ~8 s before the visitor sees anything.
 */
function retryTransientOnce(failureCount: number, error: unknown): boolean {
  if (failureCount >= 1) return false;
  return !(error instanceof ApiError && error.status !== undefined && error.status < 500);
}

export function usePublicIncidentHistory(
  org: string,
  slug: string,
  options?: PublicReadOptions,
) {
  return useQuery<{ data: PublicIncident[] }>({
    queryKey: [
      "public-incident-history",
      org,
      slug,
      options?.kioskToken ?? null,
    ],
    queryFn: () =>
      apiFetch<{ data: PublicIncident[] }>(
        withKiosk(
          `/api/v1/status-pages/${org}/${slug}/incidents`,
          options?.kioskToken,
        ),
      ),
    retry: retryTransientOnce,
    refetchInterval: options?.refetchInterval,
    enabled: !!org && !!slug && (options?.enabled ?? true),
  });
}

/** Appends `updatesDays=` (only meaningful with `include=updates`). */
export function withUpdatesDays(
  path: string,
  days: number | undefined,
): string {
  if (days === undefined) return path;
  const separator = path.includes("?") ? "&" : "?";
  return `${path}${separator}updatesDays=${days}`;
}

/**
 * One read of a public page. `slug: null` addresses the org's default page
 * (`/api/v1/status-pages/{org}`), which takes the same `include` and
 * `updatesDays` parameters as a named page.
 */
export function usePublicStatusPage(
  org: string,
  slug: string | null,
  options?: PublicReadOptions,
) {
  return useQuery<StatusPage>({
    queryKey: publicStatusPageKey(org, slug, options),
    queryFn: async () => {
      const page = await fetchPublicStatusPage(org, slug, options);
      options?.onFetched?.();
      return page;
    },
    retry: retryTransientOnce,
    placeholderData: options?.keepPrevious ? keepPreviousData : undefined,
    // The page's own refresh interval (30 s until the first payload); TV mode
    // passes its adaptive cadence, capped by the page's interval.
    refetchInterval: (query) =>
      publicRefetchInterval(options, query.state.data),
    enabled: !!org && slug !== "" && (options?.enabled ?? true),
  });
}

/** Refetch interval of the two page hooks (spec 2026-12-12-01). */
function publicRefetchInterval(
  options: PublicReadOptions | undefined,
  page: StatusPage | undefined,
): number | false {
  if (options?.refetchInterval !== undefined && options.capToPageInterval) {
    return capToPageInterval(
      options.refetchInterval,
      page?.refreshIntervalSeconds,
    );
  }
  return pageRefetchInterval(
    page?.refreshIntervalSeconds,
    options?.refetchInterval,
  );
}

/** GET of one public page read, with its include/updatesDays/kiosk params. */
function fetchPublicStatusPage(
  org: string,
  slug: string | null,
  options?: PublicReadOptions,
): Promise<StatusPage> {
  const path =
    slug === null
      ? `/api/v1/status-pages/${org}`
      : `/api/v1/status-pages/${org}/${slug}`;

  return apiFetch<StatusPage>(
    withKiosk(
      withUpdatesDays(
        withInclude(path, options?.include),
        options?.updatesDays,
      ),
      options?.kioskToken,
    ),
  );
}

/** Query-key stand-in for the default page's missing slug. */
const DEFAULT_PAGE_KEY = "__default__";

/**
 * Cache key of one public page read. The sorted/deduped include list is part
 * of the key, not just the URL: the ordinary page (no include) and TV mode
 * (include: []) must never share a cache entry for two different payload
 * shapes. `updatesDays` comes last so a prefix without it matches every window
 * of the same read.
 */
function publicStatusPageKey(
  org: string,
  slug: string | null,
  options?: PublicReadOptions,
) {
  return [
    "public-status-page",
    org,
    slug ?? DEFAULT_PAGE_KEY,
    options?.kioskToken ?? null,
    sortedInclude(options?.include) ?? null,
    options?.updatesDays ?? null,
  ];
}

/** Every optional section: the single read that refreshes a loaded page. */
const FULL_INCLUDE: PublicPageInclude[] = [
  "availability",
  "responseTime",
  "updates",
];

/**
 * The public page, loaded in stages (spec 2026-10-10-01) instead of one
 * 1.2 s blocking call:
 *
 * 1. `?include=`: sections, resources and current statuses, banner, branding.
 *    Gates the first paint.
 * 2. `?include=availability,responseTime`: availability bars and charts,
 *    merged onto the stage-1 resources by uid.
 * 3. `?include=updates`: the recent-updates timeline (7 days, widened to the
 *    page's historyDays by `showOlder`).
 *
 * Stages 2 and 3 only start once stage 1 succeeded (so a locked page 401s once
 * and nothing else fires), and a failure there leaves stage 1 on screen.
 *
 * Staging only pays on the first paint. Once all three stages have answered,
 * what they assembled is written into the cache of the single full read
 * (`?include=availability,responseTime,updates`), and from then on that one
 * call is the only thing that polls: one request per refresh instead of three.
 * The seeded entry is fresh, so the first poll waits a full interval. A return
 * visit that still finds a full read in the cache skips the stages entirely.
 */
export function useStagedPublicStatusPage(
  org: string,
  slug: string | null,
  options?: PublicReadOptions,
) {
  const queryClient = useQueryClient();
  const enabled = options?.enabled ?? true;
  // Days of updates the visitor asked for with "show older"; undefined is the
  // server's default window.
  const [olderDays, setOlderDays] = useState<number>();
  // True only while the fetch triggered by showOlder() is in flight — NOT
  // during every background poll, which would flicker the button and steal
  // focus back to the updates list every refresh interval.
  const [widening, setWidening] = useState(false);
  const sawWideningFetchRef = useRef(false);

  const fullOptions: PublicReadOptions = {
    ...options,
    include: FULL_INCLUDE,
    updatesDays: olderDays,
    keepPrevious: true,
  };
  const kioskToken = options?.kioskToken;
  const fullKey = useMemo(
    () =>
      publicStatusPageKey(org, slug, {
        kioskToken,
        include: FULL_INCLUDE,
        updatesDays: olderDays,
      }),
    [org, slug, kioskToken, olderDays],
  );
  // Matched without updatesDays: a full read of any window means the page has
  // loaded, so widening the updates refetches the one full read, not the
  // stages.
  const fullMode = queryClient
    .getQueriesData<StatusPage>({ queryKey: fullKey.slice(0, -1) })
    .some(([, data]) => data !== undefined);

  const full = usePublicStatusPage(org, slug, {
    ...fullOptions,
    enabled: fullMode && enabled,
  });

  const stagesEnabled = !fullMode && enabled;
  const detailsOptions: PublicReadOptions = {
    ...options,
    include: ["availability", "responseTime"],
    keepPrevious: true,
  };
  const updatesOptions: PublicReadOptions = {
    ...options,
    include: ["updates"],
    updatesDays: olderDays,
    keepPrevious: true,
  };
  const base = usePublicStatusPage(org, slug, {
    ...options,
    include: [],
    enabled: stagesEnabled,
    // Stages 2 and 3 start the moment stage 1 answers, not once React has
    // rendered it: that render is 35 ms in production and 250 ms under Vite.
    // Their own queries below then pick up the requests already in flight.
    onFetched: () => {
      for (const stage of [detailsOptions, updatesOptions]) {
        void queryClient.prefetchQuery({
          queryKey: publicStatusPageKey(org, slug, stage),
          queryFn: () => fetchPublicStatusPage(org, slug, stage),
        });
      }
    },
  });
  const ready = !!base.data;
  const details = usePublicStatusPage(org, slug, {
    ...detailsOptions,
    enabled: ready && stagesEnabled,
  });
  const updates = usePublicStatusPage(org, slug, {
    ...updatesOptions,
    enabled: ready && stagesEnabled,
  });

  const staged = useMemo(
    () => mergeStages(base.data, details.data, updates.data),
    [base.data, details.data, updates.data],
  );

  // Every stage has answered (a failed one too: the next poll retries it).
  const settled = base.isSuccess && !details.isPending && !updates.isPending;
  useEffect(() => {
    if (!settled || fullMode || !staged) return;
    queryClient.setQueryData(fullKey, staged);
  }, [settled, fullMode, staged, queryClient, fullKey]);

  const page = fullMode ? (full.data ?? staged) : staged;
  const historyDays = page?.historyDays ?? 0;

  // Clear the widening flag once the widened fetch has actually started and
  // settled; ignore background polls (widening stays false then).
  const wideningFetching = fullMode ? full.isFetching : updates.isFetching;
  useEffect(() => {
    if (!widening) {
      sawWideningFetchRef.current = false;
      return;
    }
    if (wideningFetching) {
      sawWideningFetchRef.current = true;
      return;
    }
    if (sawWideningFetchRef.current) setWidening(false);
  }, [widening, wideningFetching]);

  return {
    page,
    isLoading: fullMode ? full.isLoading : base.isLoading,
    error: fullMode ? full.error : base.error,
    refetch: fullMode ? full.refetch : base.refetch,
    detailsLoading: !fullMode && ready && details.isLoading,
    updatesLoading: !fullMode && ready && updates.isLoading,
    // Only the fetch started by showOlder() — not background polling.
    olderLoading: widening,
    canShowOlder: historyDays > DEFAULT_UPDATES_DAYS && olderDays === undefined,
    showOlder: () => {
      sawWideningFetchRef.current = false;
      setWidening(true);
      setOlderDays(historyDays);
    },
  };
}

/** Default window of the `updates` stage; mirrors the server's cap. */
export const DEFAULT_UPDATES_DAYS = 7;

/**
 * Overlays the details and updates stages onto the stage-1 page. Availability
 * is joined per resource uid; a resource the details stage does not know
 * (configuration changed between two polls) simply keeps no bar.
 */
export function mergeStages(
  base: StatusPage | undefined,
  details: StatusPage | undefined,
  updates: StatusPage | undefined,
): StatusPage | undefined {
  if (!base) return undefined;
  const byUid = new Map<string, ResourceAvailabilityData>();
  for (const section of details?.sections ?? []) {
    for (const resource of section.resources ?? []) {
      if (resource.availability) byUid.set(resource.uid, resource.availability);
    }
  }
  const sections = byUid.size
    ? base.sections?.map((section) => ({
        ...section,
        resources: section.resources?.map((resource) => ({
          ...resource,
          availability: byUid.get(resource.uid) ?? resource.availability,
        })),
      }))
    : base.sections;

  return {
    ...base,
    sections,
    overallAvailabilityPct:
      details?.overallAvailabilityPct ?? base.overallAvailabilityPct,
    recentUpdates: updates?.recentUpdates ?? base.recentUpdates,
  };
}

/**
 * The cheap page-level rollup — `GET …/status-pages/{org}/{slug}/summary`
 * (spec 2026-08-08-06). Mirrors the backend's `StatusPageSummaryResponse`.
 *
 * TV mode reads exactly one field off it, `overallAvailabilityPct` (spec
 * 2026-09-22-08): the same mean the full page view computes, from the same
 * enrichment with response time forced off. The rest of the shape is declared
 * because it IS what the endpoint returns, not because the board uses it — a
 * partial interface over a JSON body is how the next reader ends up re-fetching
 * something that was already on the wire.
 */
export interface StatusPageSummary {
  status: string;
  counts?: StatusCounts;
  /**
   * PAGE-level uptime over the page's history period. Absent when the page
   * hides availability or nothing has reported — the TV board then renders no
   * tile at all rather than a plausible-looking zero.
   */
  overallAvailabilityPct?: number;
  page?: {
    name: string;
    slug: string;
    url: string;
  };
  generatedAt?: string;
}

/**
 * The page-level uptime number, on its own query and its own cadence
 * (spec 2026-09-22-08).
 *
 * Separate from the page read for one reason: the number is a 7- or 90-day
 * mean, it cannot move between two polls, and on the full page view it costs
 * the entire availability enrichment. TV mode therefore narrows the page to
 * `include=` and asks for the mean here instead, five minutes apart, only once
 * the board is already on screen.
 *
 * `placeholderData: keepPreviousData` keeps the tile on screen across a key
 * change (the default-page route learns its slug one render after mount) rather
 * than blanking the number and re-showing it a second later. A plain refetch of
 * an unchanged key never blanks `data` in the first place.
 */
export function usePublicStatusPageSummary(
  org: string,
  slug: string,
  options?: PublicReadOptions,
) {
  return useQuery<StatusPageSummary>({
    queryKey: [
      "public-status-page-summary",
      org,
      slug,
      options?.kioskToken ?? null,
    ],
    queryFn: () =>
      apiFetch<StatusPageSummary>(
        withKiosk(
          `/api/v1/status-pages/${org}/${slug}/summary`,
          options?.kioskToken,
        ),
      ),
    refetchInterval: options?.refetchInterval,
    placeholderData: keepPreviousData,
    enabled: !!org && !!slug && (options?.enabled ?? true),
  });
}

export interface VersionInfo {
  version: string;
  commit: string;
  gitTime: string;
}

export function useVersion() {
  return useQuery<VersionInfo>({
    queryKey: ["version"],
    queryFn: () => apiFetch<VersionInfo>("/api/mgmt/version"),
    staleTime: Infinity,
  });
}

export interface SubscribeInput {
  org: string;
  statusPageUid: string;
  email: string;
}

// useSubscribe starts a double opt-in email subscription for a status page.
// The backend returns 202 and sends a confirmation email; the UI then shows a
// "check your inbox" state.
export function useSubscribe() {
  return useMutation<void, ApiError | NetworkError, SubscribeInput>({
    mutationFn: async ({ org, statusPageUid, email }) => {
      let response: Response;
      try {
        response = await fetch(
          `/api/v1/orgs/${org}/status-pages/${statusPageUid}/subscribers`,
          {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ email }),
          },
        );
      } catch {
        throw new NetworkError();
      }

      if (!response.ok) {
        const error = await response.json().catch(() => ({}));
        throw new ApiError(
          error.title || "Subscription failed",
          error.code || "UNKNOWN_ERROR",
          error.detail,
          response.status,
        );
      }
    },
  });
}

/**
 * Machine code the API answers a password-protected page with, alongside 401.
 * Deliberately distinct from a plain UNAUTHORIZED: it means "unlock me", not
 * "log in" — status0 has no accounts to log into.
 */
export const STATUS_PAGE_LOCKED = "STATUS_PAGE_LOCKED";

/** True when an error is the API telling us the page needs unlocking. */
export function isLockedError(error: unknown): boolean {
  return error instanceof ApiError && error.code === STATUS_PAGE_LOCKED;
}

/**
 * True when an error is the API saying the thing is not there.
 *
 * Deliberately narrower than "the request failed": on the public surface a 404
 * is a STATEMENT — this page does not exist, or is disabled, or is private —
 * whereas a 500 or a dropped connection says nothing about the page at all.
 * TV mode needs the distinction because the two deserve opposite treatments: a
 * 404 replaces the whole screen, a 5xx leaves the board up and lets the
 * staleness guard grey it (spec 2026-09-22-08).
 */
export function isNotFoundError(error: unknown): boolean {
  return error instanceof ApiError && error.status === 404;
}

/**
 * Submits the unlock password. On success the server sets a host-only,
 * HTTP-only cookie — nothing is returned to store, and nothing about the
 * password stays in JS memory beyond the form's own state.
 *
 * `slug` is optional: the org's default page is addressed without one, and the
 * server resolves it the same way the view endpoint does.
 */
export function useUnlockStatusPage(org: string, slug?: string) {
  return useMutation<void, ApiError | NetworkError, string>({
    mutationFn: async (password: string) => {
      const path = slug
        ? `/api/v1/status-pages/${org}/${slug}/unlock`
        : `/api/v1/status-pages/${org}/unlock`;

      let response: Response;
      try {
        response = await fetch(path, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ password }),
          // The whole point is the Set-Cookie that comes back; a
          // cross-origin embed must send/accept it too.
          credentials: "same-origin",
        });
      } catch {
        throw new NetworkError();
      }

      if (!response.ok) {
        const error = await response.json().catch(() => ({}));
        throw new ApiError(
          error.title || "Unlock failed",
          error.code || "UNKNOWN_ERROR",
          error.detail,
          response.status,
        );
      }
    },
  });
}

export function useDefaultStatusPage(org: string, options?: PublicReadOptions) {
  return useQuery<StatusPage>({
    queryKey: [
      "public-status-page",
      org,
      DEFAULT_PAGE_KEY,
      options?.kioskToken ?? null,
      sortedInclude(options?.include) ?? null,
    ],
    queryFn: () =>
      apiFetch<StatusPage>(
        withKiosk(
          withInclude(`/api/v1/status-pages/${org}`, options?.include),
          options?.kioskToken,
        ),
      ),
    refetchInterval: (query) =>
      publicRefetchInterval(options, query.state.data),
    enabled: !!org && (options?.enabled ?? true),
  });
}
