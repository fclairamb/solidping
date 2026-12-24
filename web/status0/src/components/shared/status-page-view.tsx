import {
  createContext,
  memo,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { withoutActiveIncidentUpdates } from "@/lib/recent-updates";
import { ChevronRight } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { StatusAnnouncer } from "./status-announcer";
import { Logo } from "@/components/ui/logo";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import {
  useVersion,
  type AvailabilityThresholds,
  type StatusPage,
  type StatusPageSection,
  type StatusPageResource,
} from "@/api/hooks";
import { useTranslation } from "react-i18next";
import {
  AvailabilityBar,
  AvailabilityBarPlaceholder,
} from "./availability-bar";
import {
  ResponseTimeChart,
  ResponseTimeChartPlaceholder,
} from "./response-time-chart";
import { WhenVisible } from "./when-visible";

import { LanguageSwitcher } from "./language-switcher";
import { ThemeToggle } from "@/components/ui/theme-toggle";
import { StatusUpdatesTimeline } from "./status-updates-timeline";
import { ActiveIncidents } from "./active-incidents";
import { MaintenanceBlocks } from "./maintenance-blocks";
import { IncidentHistory } from "./incident-history";
import { SubscribeWidget } from "./subscribe-widget";
import {
  highestSeverity,
  severityStyle,
  statusStyle,
  impactStatus,
  isDisabled,
  IMPACT_LEVELS,
} from "@/lib/status-style";
import { usePreviewCss, usePreviewTheme } from "@/lib/preview-css";
import { themeToCss } from "@/lib/theme-css";
import { displayLocale } from "@/lib/display-locale";

function getStatusLabelKey(status: string) {
  return statusStyle(status).labelKey;
}

/** "13:41" for today, "24 Sep 13:41" otherwise — the wall-clock time a
 * visitor compares against their own. */
function formatLastChecked(iso: string, locale: string): string {
  const date = new Date(iso);
  const now = new Date();
  const time = date.toLocaleTimeString(locale, {
    hour: "2-digit",
    minute: "2-digit",
  });
  if (date.toDateString() === now.toDateString()) return time;
  return `${date.toLocaleDateString(locale, { day: "numeric", month: "short" })} ${time}`;
}

/**
 * Marks a subtree as "never machine-translate this".
 *
 * Translation tools (Chrome auto-translate, the Google Translate widget,
 * translating browser extensions) rewrite a text node by MOVING it into nested
 * <font> wrappers. React's fiber still records the original parent, so the next
 * commit that removes or reorders that text node calls
 * `originalParent.removeChild(textNode)` and the DOM throws
 *
 *   NotFoundError: Failed to execute 'removeChild' on 'Node'
 *
 * which visitors see as "Something went wrong!". `index.html` already opts the
 * whole document out, but that is a *hint*: a visitor who explicitly picks
 * "Translate to…" — or any extension that ignores the document-level hint —
 * still gets the rewrite. Element-level opt-outs are honoured even then
 * (RESIDUAL ASSUMPTION: this is the behaviour the HTML spec defines for
 * `translate="no"` and what Google Translate documents for `.notranslate`; it
 * was NOT independently verified against a real Chrome translation in this
 * work, and the E2E simulation honours it by policy, so the test proves the
 * markers are on the DOM, not that Chrome obeys them).
 *
 * The rule for applying it: every element below whose TEXT CHANGES BETWEEN
 * RENDERS while its element is reused — status labels, availability
 * percentages, incident kinds, relative timestamps, the subscribe button.
 * Operator-authored content (page name, description, section and resource
 * names) deliberately does NOT carry it: that text is static for the lifetime
 * of the page, so it is safe to translate and valuable to keep translatable.
 * The version line is the one exception to "changes between renders" — it is
 * fetched once (`useVersion` uses `staleTime: Infinity` and no
 * `refetchInterval`, so it never refetches) and is opted out for consistency
 * with the rest of the machine-generated chrome, not because it churns.
 *
 * e2e/translate-resilience.spec.ts asserts these markers are on the rendered
 * DOM; see also the block comment in app.tsx.
 */
const NO_TRANSLATE = { translate: "no" } as const;

// Hero banner label per page-level overallStatus (spec 2026-08-08-05). The
// rollup itself — including the maintenance-masks-down rule and honest
// "unknown" handling — is computed server-side (models.RollupPageStatus);
// this is purely a display mapping.
function getOverallStatusLabelKey(overallStatus: string | undefined): string {
  switch (overallStatus) {
    case "operational":
      return "allSystemsOperational";
    case "degraded":
      return "someSystemsDegraded";
    case "partial":
      return "partialSystemOutage";
    case "down":
      return "systemOutage";
    case "maintenance":
      return "underMaintenance";
    case "unknown":
    default:
      return "statusUnknown";
  }
}

interface ResourceCardProps {
  /** The page's resolved availability thresholds, threaded down so the
   * response-time chart's availability strip classifies a client-merged
   * multi-region slot against the SAME numbers the availability bar above it
   * was coloured with. */
  availabilityThresholds?: AvailabilityThresholds;
  resource: StatusPageResource;
  showAvailability: boolean;
  showResponseTime: boolean;
  historyDays: number;
  /** The page shows 24 hourly buckets rather than days (historyPeriod 24h). */
  hourly: boolean;
  /**
   * Public display names covered by an OPEN incident publication, keyed by the
   * severity to colour the badge with (empty string = the operator graded the
   * incident with no severity).
   *
   * Keying on the display name is deliberate: `affectedResources` is exactly
   * the set of public names the SERVER resolved by walking this page's own
   * resources, so matching on the same string is matching on the same thing.
   * No check UID crosses into the public payload to join on, and inventing one
   * would mean exposing internal identity to do it.
   */
  affectedSeverities: Map<string, string>;
}

function ResourceCard({
  availabilityThresholds,
  resource,
  showAvailability,
  showResponseTime,
  historyDays,
  hourly,
  affectedSeverities,
}: ResourceCardProps) {
  const { t, i18n } = useTranslation();
  const detailsLoading = useContext(DetailsLoadingContext);
  const name = resource.publicName || resource.check?.name || t("unknown");
  const incidentSeverity = affectedSeverities.get(name);
  const isAffected = incidentSeverity !== undefined;
  const incidentStyle = severityStyle(incidentSeverity);
  // A declared impact (spec 2026-12-03-03) replaces the live status while the
  // incident is open; check.status stays the live value underneath.
  const impact =
    resource.impact && resource.impact !== "operational"
      ? resource.impact
      : undefined;
  const status = impact
    ? impactStatus(impact)
    : (resource.check?.status ?? "unknown");
  // A disabled check is not monitored: its status is the last one it had, so
  // the row is gray and says so, even inside a maintenance window.
  const disabled = isDisabled(resource);
  const inMaintenance = !disabled && (resource.check?.inMaintenance ?? false);
  const swatch = statusStyle(disabled ? "unknown" : status);
  const statusTooltip = disabled
    ? t("disabledLastStatus", { status: t(getStatusLabelKey(status)) })
    : t(getStatusLabelKey(status));
  const avail = resource.availability;
  const statusBadge = (
    <Badge
      variant={swatch.badgeVariant}
      className={
        disabled ? "border-border bg-muted text-muted-foreground" : undefined
      }
      data-testid="resource-status-badge"
      data-status={status}
      data-impact={impact ?? "none"}
      {...NO_TRANSLATE}
    >
      {/* A stale component says when it was last measured: "No
          data, last checked 13:41" — never "operational" (spec
          2026-09-25-02). */}
      {impact
        ? t(`impact.${impact}`)
        : status === "stale" && resource.check?.lastResultAt
          ? t("noDataLastChecked", {
              time: formatLastChecked(
                resource.check.lastResultAt,
                displayLocale(i18n),
              ),
            })
          : t(getStatusLabelKey(status))}
    </Badge>
  );

  return (
    <div
      className={`py-3 px-4 sm:px-6 transition-colors ${disabled ? "bg-muted/60 text-muted-foreground" : "hover:bg-muted/40"}`}
      data-testid="resource-row"
      data-resource-affected={isAffected ? "true" : "false"}
      data-resource-impact={impact ?? "none"}
      data-resource-disabled={disabled ? "true" : "false"}
    >
      {/* Header row */}
      {/* Wraps on narrow screens: the percentage and status badge are
          shrink-0, so on a phone they used to squeeze the name down to
          "Application ...". The name keeps its own line instead. */}
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
        <div className="flex items-center gap-3 min-w-0">
          {/* Decorative: the status word already lives in the row's badge, so
              the dot needs no tooltip — and no focusable unnamed button in
              the tab order, which the old Radix tooltip trigger put on every
              resource row of the page. */}
          <span
            aria-hidden="true"
            data-testid="resource-status-dot"
            className={`inline-block h-2.5 w-2.5 rounded-full ${swatch.color}`}
          />
          <span className="text-sm font-medium break-words sm:truncate">
            {name}
          </span>
          {resource.check?.type && (
            // Monospace + uppercase, matching how dash0's check list renders a
            // protocol tag — it reads as machine metadata, not a status.
            <Badge
              variant="outline"
              className="hidden sm:inline-flex font-mono text-[10px] uppercase tracking-wider text-muted-foreground shrink-0"
            >
              {resource.check.type}
            </Badge>
          )}
        </div>
        <div className="flex items-center gap-2 shrink-0">
          {/* "Affected" sits BEFORE the status badge: it explains the red dot
              to the left of it, and a reader scanning the row should meet the
              explanation on the way to the verdict. Only rendered for a
              resource an open publication actually names — that is the whole
              point of the badge, and rendering it everywhere would make it
              meaningless. */}
          {isAffected && (
            <Badge
              variant={incidentStyle?.badgeVariant ?? "secondary"}
              data-testid="resource-incident-badge"
              data-incident-severity={incidentSeverity || "none"}
              {...NO_TRANSLATE}
            >
              {t("resourceAffected")}
            </Badge>
          )}
          {showAvailability && avail?.overallAvailabilityPct != null && (
            <span
              className={`text-sm font-medium tabular-nums ${disabled ? "" : "text-status-ok-foreground"}`}
              data-testid="resource-availability-pct"
              {...NO_TRANSLATE}
            >
              {avail.overallAvailabilityPct.toFixed(3)}%
            </span>
          )}
          {/* Same span, same width, blank, while the availability stage is
              in flight: the badges beside it do not slide when it lands. */}
          {showAvailability && !avail && detailsLoading && (
            <span
              className="invisible text-sm font-medium tabular-nums"
              data-testid="resource-availability-pct-placeholder"
              aria-hidden="true"
            >
              99.999%
            </span>
          )}
          {inMaintenance ? (
            <Badge
              variant="warning"
              data-testid="resource-maintenance-badge"
              {...NO_TRANSLATE}
            >
              {t("scheduledMaintenance")}
            </Badge>
          ) : disabled ? (
            <Tooltip>
              <TooltipTrigger asChild>{statusBadge}</TooltipTrigger>
              <TooltipContent {...NO_TRANSLATE}>{statusTooltip}</TooltipContent>
            </Tooltip>
          ) : (
            statusBadge
          )}
        </div>
      </div>

      {/* Stage 2 (availability) has not landed yet: hold the bar's space. */}
      {showAvailability && !avail && detailsLoading && (
        <AvailabilityBarPlaceholder
          historyDays={historyDays}
          isHourly={hourly}
        />
      )}

      {/* Availability bars */}
      {showAvailability && avail?.dailyAvailability && (
        <AvailabilityBar
          dailyAvailability={avail.dailyAvailability}
          overallAvailabilityPct={avail.overallAvailabilityPct}
          historyDays={historyDays}
          bucketUnit={avail.bucketUnit}
        />
      )}

      {/* Response time chart */}
      {showResponseTime && !avail && detailsLoading && (
        <ResponseTimeChartPlaceholder />
      )}
      {showResponseTime && avail?.responseTimeSeries && (
        <WhenVisible
          placeholder={
            <ResponseTimeChartPlaceholder series={avail.responseTimeSeries} />
          }
        >
          <ResponseTimeChart
            series={avail.responseTimeSeries}
            thresholds={availabilityThresholds}
          />
        </WhenVisible>
      )}
    </div>
  );
}

/**
 * The four impact levels (spec 2026-12-03-03), shown under the component list
 * while an open incident declares one, so a reader can tell partial from
 * major outage at a glance.
 */
function ImpactLegend() {
  const { t } = useTranslation();

  return (
    <ul
      className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground"
      data-testid="impact-legend"
      {...NO_TRANSLATE}
    >
      {IMPACT_LEVELS.map((level) => (
        <li
          key={level}
          className="flex items-center gap-1.5"
          data-testid="impact-legend-item"
          data-impact={level}
        >
          <span
            className={`inline-block h-2.5 w-2.5 rounded-full ${statusStyle(impactStatus(level)).color}`}
          />
          {t(`impact.${level}`)}
        </li>
      ))}
    </ul>
  );
}

interface SectionCardProps {
  availabilityThresholds?: AvailabilityThresholds;
  section: StatusPageSection;
  showAvailability: boolean;
  showResponseTime: boolean;
  historyDays: number;
  hourly: boolean;
  affectedSeverities: Map<string, string>;
}

/** Column count of a section, 1 when the payload carries none. */
function sectionColumns(section: StatusPageSection): number {
  return Math.min(3, Math.max(1, section.settings?.columns ?? 1));
}

function SectionCard({
  availabilityThresholds,
  section,
  showAvailability,
  showResponseTime,
  historyDays,
  hourly,
  affectedSeverities,
}: SectionCardProps) {
  const { t } = useTranslation();
  const resources = section.resources ?? [];
  const columns = sectionColumns(section);
  const counts = section.statusCounts;
  const total = counts
    ? counts.operational +
      counts.degraded +
      (counts.partial ?? 0) +
      counts.down +
      counts.maintenance +
      counts.unknown
    : 0;
  // Resources but nothing counted: every check is disabled, so there is no
  // status to claim. The server still calls the section operational.
  const noActiveChecks = total === 0 && resources.length > 0;
  const status = noActiveChecks
    ? "unknown"
    : (section.status ?? "operational");

  // Open unless the operator asked for it closed AND the section is fully
  // operational: a status page never hides an outage.
  const [open, setOpen] = useState(
    !(section.settings?.collapsedByDefault && section.status === "operational"),
  );
  // Rollup summary in WORDS, not just a ratio: "2/3 operational · 1 down".
  // A colour dot is invisible to screen readers and meaningless in monochrome,
  // so the per-status tallies are spoken (and read) as localized segments —
  // non-operational statuses only when they are actually present, keeping the
  // line short on a healthy section.
  const summarySegments: string[] = [];
  if (counts && !noActiveChecks) {
    summarySegments.push(
      t("sectionSummary.operational", {
        ok: counts.operational,
        total,
      }),
    );
    if (counts.degraded)
      summarySegments.push(t("sectionSummary.degraded", { n: counts.degraded }));
    if (counts.partial)
      summarySegments.push(t("sectionSummary.partial", { n: counts.partial }));
    if (counts.down)
      summarySegments.push(t("sectionSummary.down", { n: counts.down }));
    if (counts.maintenance)
      summarySegments.push(
        t("sectionSummary.maintenance", { n: counts.maintenance }),
      );
    if (counts.unknown)
      summarySegments.push(t("sectionSummary.unknown", { n: counts.unknown }));
  }
  const summaryText = noActiveChecks
    ? t("noActiveChecks")
    : summarySegments.join(" · ");

  // A section that stops being operational on a refresh opens by itself (until
  // the visitor closes it again); it is never closed automatically.
  const previousStatus = useRef(section.status);
  useEffect(() => {
    if (
      previousStatus.current === "operational" &&
      section.status !== "operational"
    ) {
      setOpen(true);
    }
    previousStatus.current = section.status;
  }, [section.status]);

  const bodyId = `status-section-${section.slug}`;

  return (
    <Card>
      {/* Same treatment dash0 gives a card that groups a list ("Checks at a
          glance"): text-base semibold, not the text-lg it used to be, so the
          section stops competing with the page h1. The uppercase micro-label
          style is deliberately NOT used here — in dash0 that belongs to KPI
          tiles, and a section is a list container. */}
      {/* 12 px above and below the header, open or collapsed: the header
          sits at the same place in both states, and a collapsed card is a
          compact, centred row. */}
      {/* Heading wraps the toggle button (WCAG-permitted "button inside
          heading"): keyboard users get the toggle, screen-reader users get a
          heading to navigate sections by. The heading's accessible name is
          the section name; the summary lives inside the button so it is read
          with the control, not repeated as a stray heading suffix. */}
      <CardHeader className="py-3">
        <h2 className="text-base font-semibold tracking-tight">
          <button
            type="button"
            onClick={() => setOpen((value) => !value)}
            aria-expanded={open}
            aria-controls={bodyId}
            className="flex w-full items-center gap-3 text-left"
            data-testid="status-section-toggle"
            data-section-slug={section.slug}
          >
            <span className="flex-1">{section.name}</span>
            {counts && (
              <>
                <span
                  className={`inline-block h-2.5 w-2.5 rounded-full ${statusStyle(status).color}`}
                  data-testid="status-section-summary-dot"
                  data-status={status}
                />
                <span
                  className="text-sm font-normal text-muted-foreground"
                  data-testid="status-section-summary-count"
                >
                  {summaryText}
                </span>
              </>
            )}
            <ChevronRight
              aria-hidden="true"
              className={`h-4 w-4 shrink-0 text-muted-foreground transition-transform ${open ? "rotate-90" : ""}`}
              data-testid="status-section-chevron"
            />
          </button>
        </h2>
      </CardHeader>
      {open && (
        <CardContent className="px-0 pb-0" id={bodyId}>
          {resources.length === 0 ? (
            <p className="px-6 pb-4 text-sm text-muted-foreground">
              {t("noResourcesConfigured")}
            </p>
          ) : (
            <div
              className={
                columns > 1
                  ? // Literal class names, so Tailwind sees them. One column on a
                    // phone whatever the setting; the third only from `lg`.
                    `-mt-px grid grid-cols-1 md:grid-cols-2 md:gap-x-4 ${columns === 3 ? "lg:grid-cols-3" : ""}`
                  : // A disabled last row paints its background: keep it inside
                    // the card's rounded corners.
                    "divide-y [&>:last-child]:rounded-b-xl"
              }
              data-testid="section-rows"
              data-columns={columns}
            >
              {resources
                .sort((a, b) => a.position - b.position)
                .map((resource) => {
                  const row = (
                    <MemoResourceCard
                      key={resource.uid}
                      resource={resource}
                      showAvailability={showAvailability}
                      // Density is the point of columns: no response time chart.
                      showResponseTime={showResponseTime && columns === 1}
                      historyDays={historyDays}
                      hourly={hourly}
                      availabilityThresholds={availabilityThresholds}
                      affectedSeverities={affectedSeverities}
                    />
                  );
                  // A grid has no divide-y: each cell carries its own top border.
                  return columns > 1 ? (
                    <div key={resource.uid} className="border-t border-border">
                      {row}
                    </div>
                  ) : (
                    row
                  );
                })}
            </div>
          )}
        </CardContent>
      )}
    </Card>
  );
}

// A refresh hands back a page where unchanged sections, resources and updates
// keep their identity (React Query's structural sharing), so memoized, a
// refresh re-renders only what actually changed instead of every row, its bar
// segments and its chart.
const MemoSectionCard = memo(SectionCard);
const MemoResourceCard = memo(ResourceCard);
const MemoStatusUpdatesTimeline = memo(StatusUpdatesTimeline);

/**
 * Loading state of the later stages of a staged page load (see
 * useStagedPublicStatusPage). Absent means everything arrived with the page.
 */
export interface PageStages {
  detailsLoading: boolean;
  updatesLoading: boolean;
  /** A widened "show older" fetch is in flight (button disabled meanwhile). */
  olderLoading?: boolean;
  canShowOlder: boolean;
  showOlder: () => void;
}

const DetailsLoadingContext = createContext(false);

export function StatusPageView({
  page,
  org,
  stages,
}: {
  page: StatusPage;
  org: string;
  stages?: PageStages;
}) {
  const { t } = useTranslation();
  const sections = page.sections ?? [];
  // "Show older updates" focus management: after the visitor widens the
  // updates window and the fetch settles, focus moves onto the newly revealed
  // content (the timeline container) instead of dropping to <body> when the
  // button unmounts — keyboard users must not lose their place.
  const updatesListRef = useRef<HTMLDivElement>(null);
  const allUpdatesShownRef = useRef<HTMLSpanElement>(null);
  const [updatesWidened, setUpdatesWidened] = useState(false);
  const olderLoading = stages?.olderLoading ?? false;
  const canShowOlder = stages?.canShowOlder ?? false;
  useEffect(() => {
    if (!updatesWidened || olderLoading || canShowOlder) return;
    (updatesListRef.current ?? allUpdatesShownRef.current)?.focus();
  }, [updatesWidened, olderLoading, canShowOlder]);
  // Rows side by side need room: the page widens only when some section asks
  // for columns, so a one-column page renders exactly as before.
  const containerWidth = sections.some((s) => sectionColumns(s) > 1)
    ? "max-w-6xl"
    : "max-w-3xl";
  // Server-computed (spec 2026-08-08-05); falls back to "unknown" if a
  // cached/older response ever lacks the field.
  const overallStatus = page.overallStatus ?? "unknown";
  const overallStyle = statusStyle(overallStatus);
  // Supporting count for the banner. Uses the SERVER-computed per-status
  // tallies (spec 2026-08-08-05, same rollup that produced overallStatus) so
  // the headline and the count can never disagree — recounting the resources
  // client-side would silently drift from the server's rules (notably
  // maintenance masking a down check). Absent on a cached/older response, in
  // which case the line is simply omitted.
  const counts = page.statusCounts;
  // Open incident publications drive three things at once: the banner colour,
  // the active-incidents section, and the per-resource "Affected" badge. They
  // are all derived here so a resource can never be badged as affected by an
  // incident the page is not also showing.
  const activeIncidents = page.activeIncidents ?? [];
  // An open incident's thread updates are shown in its card: keep them out of
  // the timeline so the same text does not appear twice.
  const timelineUpdates = useMemo(
    () => withoutActiveIncidentUpdates(page.recentUpdates, page.activeIncidents),
    [page.recentUpdates, page.activeIncidents],
  );
  // Memoized on the incidents themselves: it is a prop of every memoized row,
  // and a fresh Map per render would re-render all of them on each refresh.
  const affectedSeverities = useMemo(() => {
    const severities = new Map<string, string>();
    for (const incident of page.activeIncidents ?? []) {
      for (const resourceName of incident.affectedResources ?? []) {
        const existing = severities.get(resourceName);
        // A resource caught by two incidents wears the worse severity.
        const worst = highestSeverity([existing, incident.severity]);
        severities.set(resourceName, worst ?? existing ?? "");
      }
    }
    return severities;
  }, [page.activeIncidents]);

  // The banner takes the WORST severity across the open incidents. When no
  // open incident carries one — the operator graded none — it stays on the
  // rollup colour rather than inventing a severity for them.
  const bannerSeverity = severityStyle(
    highestSeverity(activeIncidents.map((incident) => incident.severity)),
  );
  const resourceTotal = counts
    ? counts.operational +
      counts.degraded +
      counts.down +
      counts.maintenance +
      counts.unknown
    : 0;
  const operationalCount = counts?.operational ?? 0;
  const allResources = sections.flatMap((s) => s.resources ?? []);
  // Mean availability across the resources that actually report one. Null (and
  // the pill hidden) when none do, or when the page hides availability
  // entirely — better no number than a fabricated 100%.
  const uptimeSamples = page.showAvailability
    ? allResources
        .map((r) => r.availability?.overallAvailabilityPct)
        .filter((pct): pct is number => pct != null)
    : [];
  const aggregateUptimePct = uptimeSamples.length
    ? uptimeSamples.reduce((sum, pct) => sum + pct, 0) / uptimeSamples.length
    : null;
  const uptimePillClass = `flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-medium tabular-nums ${
    bannerSeverity?.bannerPill ?? overallStyle.bannerPill
  }`;
  const { data: versionInfo } = useVersion();
  const feedUrl = `/api/v1/status-pages/${org}/${page.slug}/feed.xml`;
  // Outside preview mode this is just page.customCss; with ?preview=1 the
  // dash0 appearance editor can drive it live over postMessage.
  const customCss = usePreviewCss(page.customCss);
  // Structured theme (settings.theme) as CSS variables; rendered before the
  // custom CSS so the operator's stylesheet still wins over it.
  const themeCss = themeToCss(usePreviewTheme(page.settings?.theme));

  // Favicon: written from here rather than from index.html so it also applies
  // on a custom domain, where the served document is the same SPA shell for
  // every page.
  //
  // index.html declares several icons (an SVG and a 32px PNG, each with its own
  // `type`/`sizes`). Rewriting the href of only one of them left the browser
  // free to pick the other, still pointing at the SolidPing mark, and left a
  // `type="image/svg+xml"` on what is usually a PNG or ICO (issue #1274). So
  // every default icon is taken out of the document and replaced by a single
  // untyped link; they are put back on unmount so navigating between two pages
  // of the same org never leaves the wrong icon behind.
  useEffect(() => {
    if (!page.faviconUrl) return;

    const defaults = Array.from(
      document.head.querySelectorAll<HTMLLinkElement>("link[rel~='icon']"),
    );
    for (const link of defaults) link.remove();

    const custom = document.createElement("link");
    custom.rel = "icon";
    custom.href = page.faviconUrl;
    document.head.appendChild(custom);

    return () => {
      custom.remove();
      for (const link of defaults) document.head.appendChild(link);
    };
  }, [page.faviconUrl]);

  return (
    <main id="main" tabIndex={-1} className="min-h-screen outline-none">
      {/* Skip link: the first focusable element on the page, so a keyboard
          visitor can jump past the brand bar straight to the content. */}
      <a
        href="#main"
        className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-50 focus:rounded focus:bg-primary focus:px-3 focus:py-2 focus:text-primary-foreground"
      >
        {t("skipToContent")}
      </a>
      {/* Operator-authored theme override. Rendered as a React TEXT CHILD, so
          React escapes it and a "</style>" in the payload cannot break out of
          the element — never dangerouslySetInnerHTML here. It sits first in
          the tree and arrives in the same payload as the content, so the page
          paints already themed (no flash of default styling). */}
      {themeCss ? (
        <style data-testid="status-theme-css">{themeCss}</style>
      ) : null}
      {customCss ? (
        <style data-testid="status-custom-css">{customCss}</style>
      ) : null}
      {/* Brand bar — white surface with a brand-pink logo. The brand
          color is confined to the logo so the page reads as one
          continuous document; the status banner below uses status
          colors only. */}
      <header className="sticky top-0 z-30 border-b border-border bg-background/80 backdrop-blur-md supports-[backdrop-filter]:bg-background/60">
        {/* h-12 (48px), not py-3 around a 32px logo (56px): this bar carries a
            logo, a name and two icon buttons, and the page repeats the name as
            an <h1> right below it — it does not need the height of a nav bar. */}
        <div className={`mx-auto flex h-12 ${containerWidth} items-center justify-between px-4`}>
          <div className="flex items-center gap-2.5">
            {/* `sp-logo` is added by <Logo> itself; `sp-page-name` here.
                Both are documented custom-CSS hooks (public API) — see
                web/docs/docs/features/status-pages.md. Do not rename. */}
            {page.logoUrl ? (
              /* An uploaded logo REPLACES the SolidPing mark rather than
                 sitting next to it — a status page wearing two logos reads as
                 a co-brand nobody asked for. `sp-logo` is kept on the <img> so
                 the documented custom-CSS hook keeps working either way, and
                 the alt text is the page name because that is what the mark
                 stands for here. */
              <img
                src={page.logoUrl}
                alt={page.name}
                className="sp-logo h-[26px] w-auto max-w-[160px] object-contain"
                data-testid="status-page-logo"
              />
            ) : page.orgLogoUrl ? (
              /* The org's own logo is the fallback before the SolidPing mark.
                 It is the org's identity, not SolidPing branding, so
                 hideBranding does not hide it. */
              <img
                src={page.orgLogoUrl}
                alt={page.orgName ?? page.name}
                className="sp-logo h-[26px] w-auto max-w-[160px] object-contain"
                data-testid="status-page-org-logo"
              />
            ) : (
              <Logo size={26} />
            )}
            <span className="sp-page-name text-sm font-semibold tracking-tight">
              {page.name}
            </span>
            {page.orgName && (
              <span
                className="truncate text-xs text-muted-foreground"
                data-testid="status-page-org-name"
              >
                {page.orgName}
              </span>
            )}
          </div>
          <div className="flex items-center gap-2">
            <LanguageSwitcher org={org} slug={page.slug} />
            <ThemeToggle />
          </div>
        </div>
      </header>

      <div
        className={`mx-auto ${containerWidth} px-4 py-12`}
        data-testid="status-page-body"
      >
        {/* Status hero — color is determined exclusively by status.
            Brand color is never used here so the banner reads as
            green / yellow / red, not as a sibling of the brand bar.

            Structure is ported from dash0's OverallStatusBanner (tinted
            gradient surface, pulsing state dot, headline + supporting count,
            trailing pill) so an operator who knows the console recognises the
            public page instantly. The <Badge> carrying
            data-testid="overall-status-badge" is kept as the trailing pill —
            e2e/overall-status-badge.spec.ts asserts on it. */}
        <div className="mb-8">
          <h1 className="sp-page-title text-2xl sm:text-3xl font-bold tracking-tight">
            {page.name}
          </h1>
          {page.description && (
            <p className="sp-page-description mt-1.5 text-sm text-muted-foreground">
              {page.description}
            </p>
          )}

          {/* A `private` page only renders for a signed-in member of its
              organization (or a kiosk screen): say so, so nobody mistakes it
              for a page they can share (spec 2026-11-27-01). */}
          {page.visibility === "private" && (
            <p
              className="sp-private-banner mt-4 rounded-md border border-border bg-muted px-3 py-2 text-sm text-muted-foreground"
              data-testid="status-page-private-banner"
            >
              {t("privateBanner", { org: page.orgName ?? page.name })}
            </p>
          )}

          <div
            className={`sp-status-banner relative overflow-hidden mt-5 rounded-xl border p-3.5 sm:p-4 shadow-sm ${
              bannerSeverity?.bannerSurface ?? overallStyle.bannerSurface
            }`}
            data-testid="overall-status-banner"
            data-incident-severity={
              bannerSeverity ? bannerSeverity.labelKey.split(".")[1] : "none"
            }
          >
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex items-center gap-3">
                <span className="relative flex h-3 w-3 shrink-0">
                  {/* The ping ring is decorative; it is skipped for the
                      "unknown" rollup, where there is no live state worth
                      drawing attention to. */}
                  {overallStatus !== "unknown" && (
                    <span
                      className={`animate-ping absolute inline-flex h-full w-full rounded-full opacity-75 ${overallStyle.color}`}
                    />
                  )}
                  <span
                    className={`relative inline-flex rounded-full h-3 w-3 ${overallStyle.color}`}
                  />
                </span>
                <div className="flex flex-wrap items-baseline gap-2">
                  {/* THE hero label. It carries data-testid="overall-status-badge"
                      because it is the element that announces the page status —
                      the name is historical (it used to be a small <Badge>) and
                      e2e/overall-status-badge.spec.ts asserts this exact text
                      for all five rollup values. Renaming the testid would break
                      that suite for no gain. */}
                  <h2
                    className={`text-sm sm:text-base font-semibold ${
                      bannerSeverity?.bannerTitle ?? overallStyle.bannerTitle
                    }`}
                    data-testid="overall-status-badge"
                    {...NO_TRANSLATE}
                  >
                    {t(getOverallStatusLabelKey(overallStatus))}
                  </h2>
                  {resourceTotal > 0 && (
                    <span
                      className="text-xs text-muted-foreground"
                      data-testid="overall-status-summary"
                      {...NO_TRANSLATE}
                    >
                      {t("servicesOperational", {
                        ok: operationalCount,
                        total: resourceTotal,
                      })}
                    </span>
                  )}
                </div>
              </div>
              {/* Trailing pill carries a DIFFERENT fact from the headline (the
                  aggregate uptime), mirroring dash0's "24h SLA Operational"
                  pill. Repeating the status label here read as a rendering
                  bug — the two sat side by side with identical text. */}
              {aggregateUptimePct != null && (
                <div
                  className={uptimePillClass}
                  data-testid="overall-uptime-pill"
                  {...NO_TRANSLATE}
                >
                  {aggregateUptimePct.toFixed(3)}% {t("uptime")}
                </div>
              )}
              {/* The pill is the mean of the per-resource numbers, so it only
                  exists once the availability stage lands. Hold its place,
                  blank, meanwhile: on a narrow screen it wraps onto its own
                  line and would push the whole page down by a line. */}
              {aggregateUptimePct == null &&
                page.showAvailability &&
                stages?.detailsLoading && (
                  <div
                    className={`${uptimePillClass} invisible`}
                    data-testid="overall-uptime-pill-placeholder"
                    aria-hidden="true"
                  >
                    99.999% {t("uptime")}
                  </div>
                )}
            </div>
          </div>
        </div>

        {/* Live announcer (sr-only): one polite message when the overall
            status or the open-incident count changes on a poll — never on the
            initial load. The visible hero stays non-live; see
            status-announcer.tsx. */}
        <StatusAnnouncer
          overallStatus={overallStatus}
          activeIncidentsCount={activeIncidents.length}
        />

        {/* Open incidents. Rendered ABOVE the component grid: a visitor who
            arrived because something is broken should read the explanation
            before hunting for a red dot. Renders nothing when all is well. */}
        <ActiveIncidents incidents={activeIncidents} />

        <MaintenanceBlocks
          blocks={page.maintenance}
          legacy={page.upcomingMaintenance}
        />

        {/* Sections */}
        <DetailsLoadingContext.Provider value={stages?.detailsLoading ?? false}>
          <div className="space-y-6">
            {sections.length === 0 ? (
              <Card>
                <CardContent className="py-12 text-center">
                  <p className="text-muted-foreground">
                    {t("noSectionsConfigured")}
                  </p>
                </CardContent>
              </Card>
            ) : (
              sections
                .sort((a, b) => a.position - b.position)
                .map((section) => (
                  <MemoSectionCard
                    key={section.uid}
                    section={section}
                    showAvailability={page.showAvailability}
                    showResponseTime={page.showResponseTime}
                    historyDays={page.historyDays}
                    hourly={page.historyPeriod === "24h"}
                    availabilityThresholds={page.availabilityThresholds}
                    affectedSeverities={affectedSeverities}
                  />
                ))
            )}
            {allResources.some(
              (resource) =>
                resource.impact && resource.impact !== "operational",
            ) && <ImpactLegend />}
          </div>
        </DetailsLoadingContext.Provider>

        {/* Recent updates timeline, unless the owner hid it
            (settings.recentUpdates.hidden). */}
        {!page.settings?.recentUpdates?.hidden &&
          (timelineUpdates.length > 0 ||
            stages?.updatesLoading ||
            stages?.canShowOlder) && (
          <section aria-label={t("status.recentUpdates")} className="mt-8">
            <h2 className="text-lg font-semibold mb-4">
              {t("status.recentUpdates")}
            </h2>
            {timelineUpdates.length > 0 ? (
              <div
                ref={updatesListRef}
                tabIndex={-1}
                className="outline-none"
                data-testid="updates-list"
              >
                <MemoStatusUpdatesTimeline updates={timelineUpdates} />
              </div>
            ) : stages?.updatesLoading ? (
              <div
                className="h-24 animate-pulse rounded bg-muted"
                data-testid="updates-skeleton"
                aria-hidden="true"
              />
            ) : null}
            {canShowOlder || (updatesWidened && olderLoading) ? (
              // The button stays mounted while the widened fetch is in flight
              // (disabled, "Loading...") so keyboard focus never drops to
              // <body>; only once it settles without more updates is it
              // replaced by the "all updates shown" note.
              <button
                type="button"
                disabled={olderLoading}
                onClick={() => {
                  setUpdatesWidened(true);
                  stages?.showOlder();
                }}
                className="mt-4 inline-flex min-h-6 items-center text-sm text-primary hover:underline disabled:opacity-60"
                data-testid="show-older-updates"
              >
                {olderLoading
                  ? t("loading")
                  : t("status.showOlderUpdates")}
              </button>
            ) : updatesWidened ? (
              // The widened fetch settled and there is nothing older: say so,
              // focusable (tabIndex=-1) so the effect above can land focus
              // here when the timeline itself is empty.
              <span
                ref={allUpdatesShownRef}
                tabIndex={-1}
                className="mt-4 inline-flex min-h-6 items-center text-sm text-muted-foreground outline-none"
                data-testid="all-updates-shown"
              >
                {t("allUpdatesShown")}
              </span>
            ) : null}
          </section>
        )}

        {/* Past incidents, collapsed by default — history matters, but not
            more than the current state. Hidden when the owner opts out
            (settings.pastIncidents.hidden). */}
        {!page.settings?.pastIncidents?.hidden && (
          <IncidentHistory org={org} slug={page.slug} />
        )}

        {/* Subscribe to updates (email double opt-in) + RSS/Atom feed, unless
            the owner hid it (settings.subscriptions.hidden). */}
        {!page.settings?.subscriptions?.hidden && (
          <section aria-label={t("subscribe.title")} className="mt-8">
            <SubscribeWidget
              org={org}
              statusPageUid={page.uid}
              feedUrl={feedUrl}
            />
          </section>
        )}

        {/* Footer — outbound brand link to solidping.io. text-brand
            (pink) signals "leaves this page" vs internal nav which
            stays primary blue.

            `sp-footer` / `sp-powered-by` / `sp-version` are documented
            custom-CSS hooks (public API) — see
            web/docs/docs/features/status-pages.md. Do not rename. */}
        <div className="sp-footer mt-12 text-center text-xs text-muted-foreground flex flex-col items-center gap-1">
          {/* White label (spec 2026-08-21-07): `hideBranding` on the PUBLIC
              payload is already the AND of the org's `whiteLabel` entitlement
              and the page's opt-in — the server resolves it so this component
              never has to know what a plan is. The version line stays either
              way: it is operational information about the instance, not a
              SolidPing advertisement, and support answers depend on it. */}
          {page.hideBranding ? null : (
            <a
              href="https://www.solidping.io"
              target="_blank"
              rel="noreferrer noopener"
              className="sp-powered-by inline-flex min-h-6 items-center gap-1.5 text-brand hover:underline"
            >
              {t("poweredBy")}
              <span className="sr-only">{t("opensInNewTab")}</span>
            </a>
          )}
          {versionInfo ? (
            // Machine-generated chrome. Note this one does NOT churn (useVersion
            // is staleTime: Infinity, never refetched) — opted out for
            // consistency / defence in depth. See NO_TRANSLATE above.
            <span className="sp-version" {...NO_TRANSLATE}>
              v{versionInfo.version}
            </span>
          ) : null}
        </div>
      </div>
    </main>
  );
}
