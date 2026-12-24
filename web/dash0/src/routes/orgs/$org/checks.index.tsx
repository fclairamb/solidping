import type { TranslateFn } from "@/lib/i18n-types";
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
} from "react";
import { useTranslation } from "react-i18next";
import { isEditableTarget, useHotkey } from "@/hooks/use-hotkey";
import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import {
  Plus,
  Sparkles,
  RefreshCw,
  MoreVertical,
  Trash2,
  Loader2,
  ChevronRight,
  ChevronDown,
  Eye,
  RotateCcw,
  FolderPlus,
  FolderSymlink,
  ListChecks,
  Pencil,
  ArrowUp,
  ArrowDown,
  Download,
  Upload,
  Waypoints,
  ArrowUpRight,
  CalendarClock,
  Ellipsis,
  Shuffle,
  BookOpen,
  Folder,
  Server,
  PanelLeftOpen,
  Columns2,
  Copy,
  LayoutTemplate,
} from "lucide-react";
import { useAIChecksEnabled } from "@/api/public-config";
import { toast } from "sonner";
import { AutoPlacementBulkDialog } from "@/components/checks/auto-placement-bulk";
import { SetRegionsBulkDialog } from "@/components/checks/set-regions-bulk";
import { MoveGroupBulkDialog } from "@/components/checks/move-group-bulk";
import { SetPeriodBulkDialog } from "@/components/checks/set-period-bulk";
import { DeleteBulkDialog } from "@/components/checks/delete-bulk";
import { SetEnabledBulkDialog } from "@/components/checks/set-enabled-bulk";
import {
  CheckStatusBadge,
  CouldNotRunBadge,
  SampleBadge,
  InvertedBadge,
  checkDotTitle,
  isPausedSample,
} from "@/components/checks/sample";
import { ChecksSamplesSection } from "@/components/checks/samples-section";
import { ChecksTemplatesLink, TemplateBadge } from "@/components/checks/templates";
import {
  ChecksGoneFromSourceFilter,
  GoneFromSourceBadge,
} from "@/components/checks/detail/check-discovery-cards";
import { ChecksSelectionContext, GroupSelectCheckbox, useChecksSelection } from "@/components/checks/selection";
import { renderedCheckRowUids, uidRange } from "@/lib/check-selection-range";
import { rememberEnabled, splitByEnabled } from "@/lib/check-selection-enabled";
import { Checkbox } from "@/components/ui/checkbox";
import {
  useInfiniteChecks,
  useRegions,
  useDeleteCheck,
  useCloneCheck,
  useCheckGroups,
  useCreateCheckGroup,
  useImportChecks,
  useConvertChecks,
  useEscalationPolicies,
  useEntitlements,
  useCheckStatsCounts,
  useStalePublications,
  useCheck,
  useUpdateCheck,
  type Check,
  type CheckGroup,
  type ConversionWarning,
  type ConvertSource,
  type EscalationPolicy,
} from "@/api/hooks";
import { useEmailAddressDomain } from "@/api/email-inbox";

import { EmailCheckTarget } from "@/components/checks/check-endpoints";
import { Button } from "@/components/ui/button";
import { SegmentedControl } from "@/components/ui/segmented-control";
import { Input } from "@/components/ui/input";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import { checkTargetOf } from "@/lib/check-target";
import { periodLabel } from "@/lib/check-scheduling";
import { hmsToSeconds } from "@/components/shared/check-form";
import { StatusBadge } from "@/components/shared/status-badge";
import { StatusDot } from "@/components/shared/status-dot";
import { CheckGroupRail } from "@/components/checks/check-group-rail";
import { CheckSplitView } from "@/components/checks/check-split-view";
import { ChecksPreviewContext, useChecksPreview, type ChecksPreview } from "@/components/checks/check-preview-context";
import { previewParamRegex, readSplitPreference, stepPreview, writeSplitPreference } from "@/lib/check-split-view";
import { useMediaQuery } from "@/hooks/use-media-query";
import { cn } from "@/lib/utils";
import { useGroupRailHidden } from "@/lib/check-group-rail";
import { PageHeader } from "@/components/shared/page-header";
import { CheckRateLimitBanner } from "@/components/shared/check-rate-limit-banner";
import { ChecksRegionOutageBanner } from "@/components/shared/region-outage-banner";
import { StalePublicationsBanner } from "@/components/shared/stale-publications-banner";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { ScopeFilter } from "@/components/checks/scope-filter";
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
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { PasswordInput } from "@/components/ui/password-input";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { QueryErrorView } from "@/components/shared/error-views";
import { ChecksFilterBar } from "@/components/checks/checks-filter-bar";
import {
  groupSlugRegex,
  useChecksFilters,
  validateChecksFiltersSearch,
  type ChecksFiltersSearch,
} from "@/components/checks/use-checks-filters";
import { checkLabel, tunnelCheckUidOf } from "@/components/checks/tunnel";
import { CheckTypeBadge } from "@/components/shared/check-type-identity";
import { ApiError, apiFetch, getApiErrorField } from "@/api/client";
import { useQueryClient } from "@tanstack/react-query";
import {
  isGroupBucketSettled,
  isGroupSectionVisible,
  streamFrontier,
} from "@/lib/check-group-buckets";
import { allowedParents, groupChildren } from "@/lib/check-group-tree";
import { useCheckGroupSlugPreview } from "@/components/shared/check-group-slug-preview";
import { ParentGroupField } from "@/components/shared/parent-group-field";
import { useAuth } from "@/contexts/AuthContext";
import { canDemoEditCheck } from "@/lib/demo";
import { statusStyle } from "@/lib/status-style";
import { rollupSectionStatus } from "@/lib/status-rollup";
import { CHECKS_LIST_POLL_MS, useLiveSubscription } from "@/contexts/LiveEventsContext";

// The delete-confirmation dialog gives focus back to the row's ⋮ button when
// it closes, instead of leaving focus on <body>. Radix's own focus return
// points at the dialog's trigger — which here lives inside the just-unmounted
// dropdown content — so the invoking button is remembered per check uid.
// After a confirmed delete the row is gone, so focus falls back to the page
// heading (see the restore call below).
const rowMenuTriggerRegistry = new Map<string, HTMLElement>();

function focusPageHeading(): void {
  const heading = document.querySelector<HTMLElement>("main h1, h1");
  if (!heading) return;
  heading.tabIndex = -1;
  heading.focus();
}

// The checks index can bucket its rows by check group (server-side entity,
// the default) or by the derived targetHost (spec 2026-08-01-04) — no
// server-side identity, purely a client-side view over the same rows.
const GROUP_BY_MODES = ["groups", "host"] as const;
type GroupByMode = (typeof GROUP_BY_MODES)[number];

interface ChecksIndexSearch extends ChecksFiltersSearch {
  groupBy?: GroupByMode;
  /** "split": the list with a check preview beside it (wide screens). */
  view?: "split";
  /** Uid of the check previewed in split view. */
  preview?: string;
  /** Only the first-boot sample checks (spec 2026-12-16-22). A boolean, so
   * the URL reads `?sample=true` (a "true" string is JSON-quoted). */
  sample?: true;
  /** Only the check templates (spec 2026-12-17-30): `?template=true`. */
  template?: true;
  /** Only the checks their discovery source no longer lists (spec
   * 2026-12-19-04): `?goneFromSource=true`. */
  goneFromSource?: true;
}

// Import sources offered by the checks-list import flow: the native SolidPing
// export document, plus the third-party converters served by
// POST /checks/import/convert.
const IMPORT_SOURCES = [
  "solidping",
  "gatus",
  "betterstack",
  "uptime-kuma",
  "uptimerobot",
  "pingdom",
  "uptime-com",
  "chrome-recorder",
] as const;
type ImportSourceId = (typeof IMPORT_SOURCES)[number];

// Sources whose payload is a file the user pastes or uploads. Better Stack is
// the odd one out: it takes an API token and the server does the fetching.
const FILE_IMPORT_SOURCES: ImportSourceId[] = ["solidping", "gatus", "uptime-kuma", "uptimerobot", "chrome-recorder"];

// Pingdom and Uptime.com accept either an API token (the server fetches) or a
// pasted GET /checks JSON payload: both inputs are shown, the token wins when filled.
const TOKEN_AND_PAYLOAD_SOURCES: ImportSourceId[] = ["pingdom", "uptime-com"];

// Accepted upload extensions per source.
const IMPORT_ACCEPT: Record<ImportSourceId, string> = {
  solidping: ".json,.yaml,.yml",
  gatus: ".yaml,.yml",
  betterstack: "",
  "uptime-kuma": ".json",
  uptimerobot: ".json",
  pingdom: ".json",
  "uptime-com": ".json",
  "chrome-recorder": ".json",
};

// Normalized preview shape shared by the native import and every converter.
interface ImportPreview {
  source: ImportSourceId;
  created: number;
  updated: number;
  errors: { index: number; slug: string; error: string }[];
  warnings: ConversionWarning[];
}

export const Route = createFileRoute("/orgs/$org/checks/")({
  component: ChecksIndexPage,
  validateSearch: (search: Record<string, unknown>): ChecksIndexSearch => ({
    // q, status, type, labels and group: the filter bar's params, shared with
    // the dashboard (spec 2026-12-18-12).
    ...validateChecksFiltersSearch(search),
    groupBy: GROUP_BY_MODES.includes(search.groupBy as GroupByMode)
      ? (search.groupBy as GroupByMode)
      : undefined,
    view: search.view === "split" ? "split" : undefined,
    preview:
      typeof search.preview === "string" && previewParamRegex.test(search.preview) ? search.preview : undefined,
    sample: search.sample === true || search.sample === "true" ? true : undefined,
    template: search.template === true || search.template === "true" ? true : undefined,
    goneFromSource:
      search.goneFromSource === true || search.goneFromSource === "true" ? true : undefined,
  }),
});

// Manual collapse/expand choices for check-group sections, persisted per org
// so a toggle survives a reload. One JSON map per org: { [groupUid]: boolean }.
// Mirrors the try/catch-guarded localStorage pattern used elsewhere in dash0
// (lib/last-auth-method.ts, api/client.ts's setSession) —
// localStorage can throw in private-browsing mode or when disabled.
function collapsedGroupsStorageKey(org: string): string {
  return `solidping_collapsed_groups_${org}`;
}

function readCollapsedGroups(org: string): Record<string, boolean> {
  if (typeof window === "undefined") return {};
  try {
    const raw = window.localStorage.getItem(collapsedGroupsStorageKey(org));
    return raw ? (JSON.parse(raw) as Record<string, boolean>) : {};
  } catch {
    return {};
  }
}

function writeCollapsedGroup(org: string, groupUid: string, collapsed: boolean): void {
  if (typeof window === "undefined") return;
  try {
    const map = readCollapsedGroups(org);
    map[groupUid] = collapsed;
    window.localStorage.setItem(collapsedGroupsStorageKey(org), JSON.stringify(map));
  } catch {
    // Ignore — private mode / storage disabled / quota exceeded. The toggle
    // still works for this session, it just won't survive a reload.
  }
}

// Severity order for the group header's compact member summary — failures
// first (the thing you came to see), the healthy count last. Same rank as the
// group rollup (models.RollupGroupStatus): down > validating > warning >
// stale > up.
const MEMBER_SUMMARY_ORDER = [
  "down",
  "degraded",
  "validating",
  "warning",
  "stale",
  "created",
  "up",
] as const;

// Builds the search object for `/orgs/$org/checks/new` that preselects a
// group (every other new-check search key explicit-`undefined`, matching the
// route's validateSearch). Shared by the group empty-state link and the
// group-header "add a check" button so the ~20-key literal isn't duplicated.
function newCheckSearchForGroup(slug: string | undefined) {
  return {
    checkType: undefined,
    checkPeriod: undefined,
    checkName: undefined,
    checkSlug: undefined,
    httpUrl: undefined,
    httpMethod: undefined,
    host: undefined,
    port: undefined,
    url: undefined,
    domain: undefined,
    username: undefined,
    database: undefined,
    expectedStatus: undefined,
    timeout: undefined,
    label: undefined,
    region: undefined,
    group: slug,
    confirmationPeriod: undefined,
    recoveryPeriod: undefined,
    section: undefined,
  };
}

// Renders memberStatusCounts as a compact, localized summary: "3/3 up" when
// every counted member is up (exactly the collapse-eligible case), otherwise
// severity-ordered parts like "1 down · 3 up". Returns null when there are no
// counted (enabled) members at all.
function formatMemberSummary(
  counts: Record<string, number> | undefined,
  t: TranslateFn,
): string | null {
  if (!counts) return null;
  const total = Object.values(counts).reduce((sum, n) => sum + n, 0);
  if (total === 0) return null;

  const upCount = counts.up ?? 0;
  if (upCount === total) {
    return t("checks:groupSummary.allUp", { count: total });
  }

  const seen = new Set<string>();
  const parts: string[] = [];
  for (const status of MEMBER_SUMMARY_ORDER) {
    const count = counts[status] ?? 0;
    if (count <= 0) continue;
    seen.add(status);
    parts.push(
      t("checks:groupSummary.part", {
        count,
        label: t(`checks:groupSummary.${status}`, { defaultValue: status }),
      }),
    );
  }
  // Any status outside the known order (future wire values) still counts.
  for (const [status, count] of Object.entries(counts)) {
    if (seen.has(status) || count <= 0) continue;
    parts.push(t("checks:groupSummary.part", { count, label: status }));
  }
  return parts.join(" · ");
}

// Host bucket sections have no server-side identity (unlike check groups,
// which carry a precomputed status/memberStatusCounts from the API) — the
// aggregate status here is a pure client-side function of the currently
// loaded rows, following the exact same worst-of precedence as
// models.RollupGroupStatus (server/internal/db/models/check_group_status.go),
// rank down > validating > warning > stale > up: down if every considered
// (enabled) member is down, degraded if some (not all) are down, validating
// if none are down but at least one is validating, warning if none are
// down/validating but at least one is warning, stale ("No data") if otherwise
// any member stopped reporting — an all-stale section reads stale, never
// created — up if at least one is up, otherwise created.
function computeHostSectionStatus(checks: Check[]): {
  status: string;
  counts: Record<string, number>;
} {
  const counts: Record<string, number> = {};
  for (const check of checks) {
    if (check.enabled === false) continue;
    const status = check.status ?? "created";
    counts[status] = (counts[status] ?? 0) + 1;
  }

  return { status: rollupSectionStatus(counts), counts };
}

// A group/host section is an elevated card whose header is a tinted band with
// a status-coloured accent on its left edge, so it reads as a container
// heading rather than as another row of the table it wraps.
const SECTION_CARD_CLASS = "overflow-hidden rounded-xl border bg-card shadow-card";
const SECTION_HEADER_CLASS =
  "relative flex items-center justify-between gap-2 pl-5 pr-4 py-3 cursor-pointer bg-muted hover:bg-muted/70 transition-colors flex-wrap";

// The group header while a search or group filter force-expands it: same
// layout, but not clickable (no pointer, no hover tint).
const SECTION_HEADER_FORCED_CLASS =
  "relative flex items-center justify-between gap-2 pl-5 pr-4 py-3 bg-muted flex-wrap";

// Presentational: a by-host bucket. No group entity backs it (no edit link,
// no move up/down, no escalation indicator) — just the hostname, member
// count, and the client-computed rollup status/summary, reusing the same
// collapse-by-default-when-up behavior as CheckGroupSection. Collapse choices
// are session-only (component state, not persisted): unlike a group uid, a
// hostname bucket has no stable identity across a check's config edits, so
// persisting it per-org would accumulate stale keys.
function HostSection({
  hostKey,
  checks,
  org,
  onDeleteCheck,
  onChangeGroup,
  groups,
  checksByUid,
}: {
  /** null = the trailing "no host" bucket (checks with no derivable targetHost). */
  hostKey: string | null;
  checks: Check[];
  org: string;
  onDeleteCheck: (uid: string) => void;
  onChangeGroup: (check: Check) => void;
  groups: CheckGroup[];
  checksByUid: Map<string, Check>;
}) {
  const { t } = useTranslation("checks");
  const isNoHost = hostKey === null;
  const { status, counts } = useMemo(() => computeHostSectionStatus(checks), [checks]);
  const memberSummary = formatMemberSummary(counts, t);

  const [manualOverride, setManualOverride] = useState<boolean | null>(null);
  const defaultCollapsed = status === "up";
  const collapsed = manualOverride ?? defaultCollapsed;
  const toggleCollapsed = () => setManualOverride(!collapsed);

  return (
    <div className={SECTION_CARD_CLASS} data-testid="host-section">
      <div
        className={SECTION_HEADER_CLASS}
        onClick={toggleCollapsed}
        role="button"
        tabIndex={0}
        aria-expanded={!collapsed}
        onKeyDown={(e) => {
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault();
            toggleCollapsed();
          }
        }}
        data-testid="host-section-header"
      >
        <span
          aria-hidden
          className={`absolute inset-y-0 left-0 w-1 ${statusStyle(status).color}`}
        />
        <div className="flex items-center gap-2 min-w-0 flex-wrap">
          <span className="inline-flex shrink-0">
            {collapsed ? (
              <ChevronRight className="h-4 w-4 text-muted-foreground" />
            ) : (
              <ChevronDown className="h-4 w-4 text-muted-foreground" />
            )}
          </span>
          <span
            className={`text-base md:text-sm font-semibold truncate ${isNoHost ? "text-muted-foreground italic" : ""}`}
            data-testid="host-section-name"
            data-host-name={hostKey ?? ""}
          >
            {isNoHost ? t("noHostBucket") : hostKey}
          </span>
          <span data-testid="host-section-status-badge">
            <StatusBadge status={status} />
          </span>
          {memberSummary && (
            <span
              className="text-xs text-muted-foreground whitespace-nowrap"
              data-testid="host-section-member-summary"
            >
              {memberSummary}
            </span>
          )}
          <Badge variant="secondary" className="text-xs">
            {checks.length}
          </Badge>
        </div>
      </div>

      {!collapsed && (
        <div className="border-t">
          <ChecksTable
            checks={checks}
            org={org}
            onDelete={onDeleteCheck}
            onChangeGroup={onChangeGroup}
            groups={groups}
            checksByUid={checksByUid}
          />
        </div>
      )}
    </div>
  );
}

function CheckRow({
  check,
  org,
  onDelete,
  onChangeGroup,
  groups,
  checksByUid,
}: {
  check: Check;
  org: string;
  onDelete: (uid: string) => void;
  onChangeGroup: (check: Check) => void;
  groups: CheckGroup[];
  /** Every check loaded on this page, keyed by uid — used to resolve a
   * tunneled check's bastion name without an extra request. */
  checksByUid: Map<string, Check>;
}) {
  const { t } = useTranslation("checks");
  const { user } = useAuth();
  const { data: emailDomain } = useEmailAddressDomain();
  // Politeness, never safety (spec 2026-09-06-02): the server refuses a demo
  // session's edit or delete of a check it did not create. Hiding the actions
  // just spares the visitor a menu whose only outcome would be a toast.
  // The server answers canEdit from the caller's role and teams (spec
  // 2026-12-08-03); a demo visitor additionally edits only their own checks.
  const canEdit =
    check.canEdit !== false && canDemoEditCheck(user?.isDemo, user?.uid, check.createdBy);
  const tunnelUid = tunnelCheckUidOf(check);
  const loadedBastion = tunnelUid ? checksByUid.get(tunnelUid) : undefined;
  // The bastion is usually loaded on this page already (no request). It is
  // not when a search or filter leaves it out, or it sits on a page not loaded
  // yet: fetch it then, so the tooltip still names it instead of falling back
  // to the generic label. One shared ["check", org, uid] cache entry, so rows
  // tunneled through the same bastion make one request between them.
  const { data: fetchedBastion } = useCheck(org, tunnelUid && !loadedBastion ? tunnelUid : "");
  const bastion = loadedBastion ?? fetchedBastion;

  function renderTarget(): React.ReactNode {
    if (check.type === "heartbeat") {
      return check.slug || "heartbeat";
    }

    if (check.type === "email") {
      const token = check.config?.token as string | undefined;
      if (!token || !emailDomain) {
        return check.slug || "email";
      }
      return <EmailCheckTarget token={token} domain={emailDomain} />;
    }

    return checkTargetOf(check.config) || check.slug;
  }

  const navigate = useNavigate();
  const cloneCheck = useCloneCheck(org);
  // Same flow as the detail page's Clone (check-detail-header.tsx): the copy
  // opens in its edit form, since a clone is made to be changed (#1482).
  const handleClone = async () => {
    try {
      const newCheck = await cloneCheck.mutateAsync(check.uid);
      toast.success(t("checks:detail.cloned"));
      navigate({
        to: "/orgs/$org/checks/$checkUid/edit",
        params: { org, checkUid: newCheck.uid! },
      });
    } catch {
      toast.error(t("checks:detail.cloneFailed"));
    }
  };

  // "Try again" on a sample paused because it never worked here: enabling it
  // puts it back to pending server-side (spec 2026-12-16-22).
  const pausedSample = isPausedSample(check);
  const updateCheck = useUpdateCheck(org, check.uid);
  const handleTryAgain = async () => {
    try {
      await updateCheck.mutateAsync({ enabled: true });
      toast.success(t("samples.tryAgainToast"));
    } catch {
      toast.error(t("samples.tryAgainFailed"));
    }
  };

  const durationMs = check.lastResult?.durationMs;
  const periodSeconds = check.period ? hmsToSeconds(check.period) : 0;
  const interval = periodLabel(t, periodSeconds);
  const selection = useChecksSelection();
  const preview = useChecksPreview();
  const previewed = preview.active && preview.previewUid === check.uid;

  const checkName = check.name || check.slug || check.uid?.slice(0, 8);

  return (
    <TableRow
      className={cn("hover:bg-muted/40 transition-colors", previewed && "bg-accent/60 hover:bg-accent/60")}
      data-testid="check-row"
      data-check-uid={check.uid}
      data-state={selection.selected.has(check.uid) ? "selected" : undefined}
      data-previewed={previewed ? "true" : undefined}
    >
      <TableCell className="w-10 pr-0">
        <Checkbox
          checked={selection.selected.has(check.uid)}
          onClick={(e) => {
            // Shift-click selects the range from the last clicked row. Radix
            // skips its own toggle when the click is default-prevented.
            if (e.shiftKey && selection.selectRange(check.uid)) e.preventDefault();
          }}
          onCheckedChange={() => selection.toggle(check.uid)}
          aria-label={t("bulkSelection.selectRow")}
          data-testid="check-row-checkbox"
        />
      </TableCell>
      <TableCell className="max-w-0">
        <div className="flex items-center gap-2 min-w-0">
          <Tooltip>
            <TooltipTrigger asChild>
              <Link
                to="/orgs/$org/checks/$checkUid"
                params={{ org, checkUid: check.uid }}
                search={{ graphPeriod: undefined, graphFull: undefined, region: undefined }}
                className="flex items-center gap-2 hover:underline font-medium min-w-0"
                aria-current={previewed ? "true" : undefined}
                data-testid="check-row-name-link"
                onClick={(e) => {
                  // Split view: a plain click previews; Ctrl/Cmd/Shift/middle
                  // click still opens the check page.
                  if (!preview.active || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
                  e.preventDefault();
                  preview.select(check.uid);
                }}
              >
                {!check.template && (
                  <StatusDot
                    status={check.status ?? check.lastResult?.status}
                    enabled={check.enabled}
                    title={checkDotTitle(check, t)}
                  />
                )}
                <span
                  className="min-w-0 truncate"
                  data-testid="check-row-name"
                  data-check-name={checkName}
                >
                  {checkName}
                </span>
              </Link>
            </TooltipTrigger>
            <TooltipContent data-testid="check-row-name-tooltip">{checkName}</TooltipContent>
          </Tooltip>
          {check.template && <TemplateBadge className="shrink-0" />}
          {tunnelUid && (
            <Tooltip>
              <TooltipTrigger asChild>
                <span
                  className="inline-flex text-muted-foreground"
                  data-testid="check-tunnel-indicator"
                >
                  <Waypoints className="h-3.5 w-3.5" />
                </span>
              </TooltipTrigger>
              <TooltipContent data-testid="check-tunnel-tooltip">
                {t("tunnel.viaTooltip", { name: bastion ? checkLabel(bastion) : t("tunnel.viaTitle") })}
              </TooltipContent>
            </Tooltip>
          )}
        </div>
        {/* Below md the Target column is hidden: the target moves under the
            name, so a phone still tells two similarly named checks apart. The
            sample badge (type column, hidden below sm) and the paused state
            (status column, hidden below md) join it there. */}
        <div className="mt-0.5 flex min-w-0 items-center gap-1.5 pl-[18px] md:hidden">
          {check.sample && <SampleBadge className="sm:hidden" />}
          {check.inverted && <InvertedBadge className="text-xs sm:hidden" />}
          {check.discovery?.goneAt && <GoneFromSourceBadge className="shrink-0 text-xs sm:hidden" />}
          {pausedSample && <CouldNotRunBadge />}
          <span className="min-w-0 truncate font-mono text-xs text-muted-foreground" title={checkTargetOf(check.config) || check.slug}>{renderTarget()}</span>
          {interval && (
            <span
              className="shrink-0 whitespace-nowrap text-xs text-muted-foreground"
              data-testid="check-period-mobile"
            >
              <span aria-hidden="true">· </span>
              {interval}
            </span>
          )}
        </div>
      </TableCell>
      <TableCell className="hidden sm:table-cell">
        <div className="flex items-center gap-1.5">
          <CheckTypeBadge type={check.type} />
          {check.internal && (
            <Badge variant="secondary" className="text-xs">
              {t("internal")}
            </Badge>
          )}
          {check.sample && <SampleBadge />}
          {check.inverted && <InvertedBadge className="text-xs" />}
          {check.discovery?.goneAt && <GoneFromSourceBadge className="shrink-0 text-xs" />}
        </div>
      </TableCell>
      <TableCell className="hidden md:table-cell text-muted-foreground font-mono text-xs max-w-0 truncate">
        {renderTarget()}
      </TableCell>
      <TableCell className="hidden md:table-cell">
        {!check.template && <CheckStatusBadge check={check} />}
      </TableCell>
      <TableCell className="hidden md:table-cell whitespace-nowrap">
        <span
          className="text-xs text-muted-foreground"
          data-testid="check-period"
        >
          {interval || "—"}
        </span>
      </TableCell>
      <TableCell>
        {/* Plain tabular text: the status column already carries the color,
            and a colored chip per row turned the column into noise. */}
        <span
          className="font-mono text-xs tabular-nums text-muted-foreground"
          data-testid="check-duration"
        >
          {durationMs != null ? `${Math.round(durationMs)}ms` : "—"}
        </span>
      </TableCell>
      <TableCell>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              variant="ghost"
              size="icon"
              // after:-inset-1.5 pads the 32px icon button out to a 44px
              // touch target without changing the visible chrome.
              className="relative h-8 w-8 after:absolute after:-inset-1.5 after:content-['']"
              data-testid="check-row-menu"
              aria-label={t("rowActionsFor", { name: check.name ?? check.slug })}
              ref={(el) => {
                // Remembered so the delete confirmation can give focus back
                // to this button when it closes (see rowMenuTriggerRegistry).
                if (el) rowMenuTriggerRegistry.set(check.uid, el);
                else rowMenuTriggerRegistry.delete(check.uid);
              }}
            >
              <MoreVertical className="h-4 w-4" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            {pausedSample && canEdit && (
              <>
                <DropdownMenuItem
                  disabled={updateCheck.isPending}
                  onSelect={handleTryAgain}
                  data-testid="check-row-try-again"
                >
                  <RotateCcw className="mr-2 h-4 w-4" />
                  {t("samples.tryAgain")}
                </DropdownMenuItem>
                <DropdownMenuSeparator />
              </>
            )}
            <DropdownMenuItem asChild>
              <Link
                to="/orgs/$org/checks/$checkUid"
                params={{ org, checkUid: check.uid }}
                search={{ graphPeriod: undefined, graphFull: undefined, region: undefined }}
              >
                <Eye className="mr-2 h-4 w-4" />
                {t("menu.viewDetails")}
              </Link>
            </DropdownMenuItem>
            {canEdit && (
              <DropdownMenuItem asChild>
                <Link
                  to="/orgs/$org/checks/$checkUid/edit"
                  params={{ org, checkUid: check.uid }}
                  data-testid="check-row-edit-action"
                >
                  <Pencil className="mr-2 h-4 w-4" />
                  {t("menu.edit")}
                </Link>
              </DropdownMenuItem>
            )}
            <DropdownMenuItem
              disabled={cloneCheck.isPending}
              onSelect={handleClone}
              data-testid="check-row-clone-action"
            >
              <Copy className="mr-2 h-4 w-4" />
              {t("checks:detail.clone")}
            </DropdownMenuItem>
            {!check.template && (
              <DropdownMenuItem asChild>
                <Link
                  to="/orgs/$org/checks/$checkUid/save-as-template"
                  params={{ org, checkUid: check.uid }}
                  data-testid="check-row-save-as-template"
                >
                  <LayoutTemplate className="mr-2 h-4 w-4" />
                  {t("templates.saveAs")}
                </Link>
              </DropdownMenuItem>
            )}
            {canEdit && groups.length > 0 && (
              <>
                <DropdownMenuSeparator />
                <DropdownMenuItem
                  onClick={() => onChangeGroup(check)}
                  data-testid="change-group-action"
                >
                  <FolderSymlink className="mr-2 h-4 w-4" />
                  {t("menu.changeGroup")}
                </DropdownMenuItem>
              </>
            )}
            {canEdit && (
              <>
                <DropdownMenuSeparator />
                <DropdownMenuItem
                  className="text-destructive"
                  onClick={() => onDelete(check.uid)}
                >
                  <Trash2 className="mr-2 h-4 w-4" />
                  {t("menu.delete")}
                </DropdownMenuItem>
              </>
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      </TableCell>
    </TableRow>
  );
}

function ChecksTable({
  checks,
  org,
  onDelete,
  onChangeGroup,
  groups,
  checksByUid,
  elevated = false,
}: {
  checks: Check[];
  org: string;
  onDelete: (uid: string) => void;
  onChangeGroup: (check: Check) => void;
  groups: CheckGroup[];
  checksByUid: Map<string, Check>;
  /** True for a table standing directly on the page background (the
   * ungrouped section) — gives it the shadow-card "list surface" treatment
   * from maintenance-windows/design-reference. False (default) for a table
   * nested inside a CheckGroupSection/HostSection, which already supplies
   * its own bordered rounded-lg card — stacking another elevated card inside
   * it would double the framing. */
  elevated?: boolean;
}) {
  const { t } = useTranslation("checks");
  const table = (
    <Table>
      <TableHeader className="bg-muted/30">
        <TableRow>
          <TableHead className="w-10 pr-0">
            <span className="sr-only">{t("common:selectColumn")}</span>
            <GroupSelectCheckbox uids={checks.map((check) => check.uid)} />
          </TableHead>
          <TableHead className="md:w-[40%]">{t("table.name")}</TableHead>
          <TableHead className="hidden sm:table-cell">{t("table.type")}</TableHead>
          <TableHead className="hidden md:table-cell w-[25%]">{t("table.target")}</TableHead>
          <TableHead className="hidden md:table-cell">{t("table.status")}</TableHead>
          <TableHead className="hidden md:table-cell whitespace-nowrap">{t("table.interval")}</TableHead>
          <TableHead className="w-20">{t("table.response")}</TableHead>
          <TableHead className="w-12">
            <span className="sr-only">{t("common:actions")}</span>
          </TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {checks.map((check) => (
          <CheckRow
            key={check.uid}
            check={check}
            org={org}
            onDelete={onDelete}
            onChangeGroup={onChangeGroup}
            groups={groups}
            checksByUid={checksByUid}
          />
        ))}
      </TableBody>
    </Table>
  );

  if (elevated) {
    return (
      <div className="overflow-hidden rounded-xl border bg-card shadow-card">
        <div className="overflow-x-auto">{table}</div>
      </div>
    );
  }

  return <div className="rounded-md border">{table}</div>;
}

// Presentational: the checks it shows come from the page-level batched query
// (bucketed by checkGroupUid), not from its own request. Collapsing no longer
// affects request cost — there is a single query for the whole page.
/**
 * An invisible marker that asks the page-level stream for its next page while
 * it is near the viewport. An expanded group whose bucket is not settled
 * renders one, so opening it loads its checks right away instead of waiting
 * for the page-level sentinel, which can sit many sections below
 * (fclairamb/solidping-business#120). The observer is re-created whenever
 * `onVisible` changes identity (it does when a fetch starts or ends), and a
 * fresh observer reports the current intersection, so the loading chains until
 * the group settles or the marker leaves the viewport.
 */
function LoadMoreSentinel({ onVisible }: { onVisible: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) onVisible();
      },
      { rootMargin: "600px 0px", threshold: 0 },
    );
    observer.observe(el);
    return () => observer.disconnect();
  }, [onVisible]);
  return <div ref={ref} aria-hidden className="h-px" data-testid="group-load-more-sentinel" />;
}

function CheckGroupSection({
  group,
  org,
  checks,
  isLoading,
  onLoadMore,
  error,
  search,
  isFiltering,
  isFirst,
  isLast,
  onMoveUp,
  onMoveDown,
  onDeleteCheck,
  onChangeGroup,
  groups,
  checksByUid,
  escalationPolicyByUid,
  onFilterGroup,
  filterActive,
  forceExpanded,
  subGroups,
  hasSubGroups,
}: {
  group: CheckGroup;
  /** The rendered sections of the group's visible sub-groups (spec
   * 2026-12-08-02), shown under its own checks and hidden with it. */
  subGroups?: ReactNode;
  /** True when the group has sub-groups at all: an empty parent then shows
   * them rather than a "No checks" placeholder. */
  hasSubGroups: boolean;
  /** Sets ?group=<slug> on the page, or clears it when undefined. */
  onFilterGroup: (slug: string | undefined) => void;
  /** True when ?group= already names this group: its name then clears the
   * filter instead of re-applying it (#1307). */
  filterActive: boolean;
  /** True while a group filter is active: the single shown section opens. */
  forceExpanded: boolean;
  /** Fetches the stream's next page, if any and none is in flight. */
  onLoadMore: () => void;
  org: string;
  checks: Check[];
  isLoading: boolean;
  error: unknown;
  search: string;
  /** True when any of the four filter dimensions (search/status/labels/
   * internal) is active — see spec 2026-08-02-07. While true, the header
   * shows the count of *matching* checks (bucket length) instead of the
   * unfiltered group.checkCount/memberStatusCounts, so it never contradicts
   * the filtered rows below it. */
  isFiltering: boolean;
  isFirst: boolean;
  isLast: boolean;
  onMoveUp: () => void;
  onMoveDown: () => void;
  onDeleteCheck: (uid: string) => void;
  onChangeGroup: (check: Check) => void;
  groups: CheckGroup[];
  checksByUid: Map<string, Check>;
  escalationPolicyByUid: Map<string, EscalationPolicy>;
}) {
  const { t } = useTranslation("checks");

  // Manual toggles win over the status-based default and persist per org,
  // keyed by group uid (see readCollapsedGroups/writeCollapsedGroup above).
  // `null` means "no manual choice yet" — fall back to the default.
  const [manualOverride, setManualOverride] = useState<boolean | null>(() => {
    const stored = readCollapsedGroups(org)[group.uid];
    return stored === undefined ? null : stored;
  });
  // Groups whose rollup status is "up" start collapsed — anything else
  // (down/degraded/warning/validating/created) starts expanded so the
  // failure that brought the user here is immediately visible.
  const defaultCollapsed = group.status === "up";
  // Searching or filtering by group always force-expands (without touching
  // the persisted choice) so matches are never hidden behind a collapsed
  // section. While forced, the header is not a toggle at all: no chevron, no
  // button role, and a click writes nothing, so a collapsed state the user
  // never saw can't be persisted.
  const forced = Boolean(search) || forceExpanded;
  const collapsed = forced ? false : (manualOverride ?? defaultCollapsed);

  const toggleCollapsed = () => {
    if (forced) return;
    const next = !collapsed;
    setManualOverride(next);
    writeCollapsedGroup(org, group.uid, next);
  };

  const escalationPolicy = group.escalationPolicyUid
    ? escalationPolicyByUid.get(group.escalationPolicyUid)
    : undefined;
  // While filtering, the unfiltered member-status breakdown would contradict
  // the (filtered) rows shown below it, so it's dropped in favor of the plain
  // matching count on the badge below.
  const memberSummary = isFiltering
    ? undefined
    : formatMemberSummary(group.memberStatusCounts, t);

  return (
    <div className={SECTION_CARD_CLASS} data-testid="group-section">
      <div
        className={forced ? SECTION_HEADER_FORCED_CLASS : SECTION_HEADER_CLASS}
        {...(forced
          ? {}
          : {
              onClick: toggleCollapsed,
              role: "button",
              tabIndex: 0,
              "aria-expanded": !collapsed,
              onKeyDown: (e: KeyboardEvent) => {
                if (e.key === "Enter" || e.key === " ") {
                  e.preventDefault();
                  toggleCollapsed();
                }
              },
            })}
        data-testid="group-header"
        data-force-expanded={forced ? "true" : undefined}
      >
        <span
          aria-hidden
          className={`absolute inset-y-0 left-0 w-1 ${statusStyle(group.status).color}`}
        />
        <div className="flex items-center gap-2 min-w-0 flex-wrap">
          {!forced && (
            <Tooltip>
              <TooltipTrigger asChild>
                <span
                  className="inline-flex shrink-0"
                  data-testid="group-collapse-toggle"
                >
                  {collapsed ? (
                    <ChevronRight className="h-4 w-4 text-muted-foreground" />
                  ) : (
                    <ChevronDown className="h-4 w-4 text-muted-foreground" />
                  )}
                </span>
              </TooltipTrigger>
              <TooltipContent>
                {collapsed ? t("menu.expandGroup") : t("menu.collapseGroup")}
              </TooltipContent>
            </Tooltip>
          )}
          <button
            type="button"
            className="text-base md:text-sm font-semibold truncate text-left hover:underline"
            data-testid="group-filter-link"
            aria-pressed={filterActive}
            title={filterActive ? t("menu.showAllGroups") : t("menu.filterOnGroup")}
            onClick={(e) => {
              e.stopPropagation();
              onFilterGroup(filterActive ? undefined : group.slug);
            }}
            // Keep Enter/Space from also toggling the header's collapse, but
            // let every other key bubble: Escape must still reach the page's
            // reset-filters shortcut once this button has focus (it keeps
            // focus after a click, solidping-business#124).
            onKeyDown={(e) => {
              if (e.key === "Enter" || e.key === " ") e.stopPropagation();
            }}
          >
            <span data-testid="group-name" data-group-name={group.name}>{group.name}</span>
          </button>
          <span data-testid="group-status-badge">
            <StatusBadge status={group.status} />
          </span>
          {memberSummary && (
            <span
              className="text-xs text-muted-foreground whitespace-nowrap"
              data-testid="group-member-summary"
            >
              {memberSummary}
            </span>
          )}
          <Badge
            variant="secondary"
            className="text-xs"
            data-testid="group-check-count"
          >
            {isFiltering ? checks.length : group.checkCount}
          </Badge>
          {group.escalationPolicyUid && (
            <Tooltip>
              <TooltipTrigger asChild>
                <span
                  className="inline-flex text-muted-foreground"
                  data-testid="group-escalation-indicator"
                >
                  <ArrowUpRight className="h-3.5 w-3.5" />
                </span>
              </TooltipTrigger>
              <TooltipContent>
                {t("groupForm.indicatorTooltip", {
                  name: escalationPolicy
                    ? `${escalationPolicy.name}${(escalationPolicy.stepCount ?? escalationPolicy.steps?.length ?? 0) === 0 ? " — silent" : ""}`
                    : "…",
                })}
              </TooltipContent>
            </Tooltip>
          )}
        </div>
        {/* Only what the caller may change (spec 2026-12-08-03). */}
        {group.canEdit !== false && (
        <div
          className="flex items-center gap-1"
          onClick={(e) => e.stopPropagation()}
        >
          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="icon"
                className="h-8 w-8"
                aria-label={t("addCheckToGroup")}
                data-testid="group-add-check-button"
                asChild
              >
                <Link
                  to="/orgs/$org/checks/new"
                  params={{ org }}
                  search={newCheckSearchForGroup(group.slug)}
                >
                  <Plus className="h-4 w-4" />
                </Link>
              </Button>
            </TooltipTrigger>
            <TooltipContent>{t("addCheckToGroup")}</TooltipContent>
          </Tooltip>
          <Button
            variant="ghost"
            size="icon"
            className="h-8 w-8"
            aria-label={t("menu.moveUp")}
            disabled={isFirst}
            onClick={onMoveUp}
            data-testid="group-move-up-button"
          >
            <ArrowUp className="h-4 w-4" />
          </Button>
          <Button
            variant="ghost"
            size="icon"
            className="h-8 w-8"
            aria-label={t("menu.moveDown")}
            disabled={isLast}
            onClick={onMoveDown}
            data-testid="group-move-down-button"
          >
            <ArrowDown className="h-4 w-4" />
          </Button>
          <Button
            variant="ghost"
            size="icon"
            className="h-8 w-8"
            aria-label={t("menu.editGroup")}
            data-testid="group-edit-button"
            asChild
          >
            <Link
              to="/orgs/$org/check-groups/$uid/edit"
              params={{ org, uid: group.uid }}
            >
              <Pencil className="h-4 w-4" />
            </Link>
          </Button>
        </div>
        )}
      </div>

      {!collapsed && (
        <div className="border-t">
          {/* Rows win over the loading branch: an already-populated bucket
           * keeps rendering its rows while the page-level stream continues.
           * A still-empty bucket reads as loading (skeletons) as long as the
           * stream can still deliver more for this group (`isLoading` is
           * false once the sort=group stream is drained or has moved past
           * this group, see isGroupBucketSettled) — the truthful "no checks"
           * empty state shows as soon as the bucket is final.
           *
           * Exception: when NOT filtering, `group.checkCount` is the
           * authoritative server-side total (independent of the loaded
           * pages — see the comment above `checksByGroup`). If it's already
           * 0, no page of the stream can ever deliver a row for this group,
           * so treating an empty bucket as "still loading" would show
           * skeletons forever on orgs with more checks than one page. Skip
           * straight to the empty state instead. While filtering, keep
           * deferring to the stream — `checkCount` is the unfiltered total,
           * so a filtered-to-zero bucket may still be genuinely loading. */}
          {error ? (
            <div className="p-4 text-sm text-destructive">
              {t("failedToLoadChecks")}
            </div>
          ) : checks.length > 0 ? (
            <ChecksTable
              checks={checks}
              org={org}
              onDelete={onDeleteCheck}
              onChangeGroup={onChangeGroup}
              groups={groups}
              checksByUid={checksByUid}
            />
          ) : hasSubGroups && (!isLoading || (!isFiltering && group.checkCount === 0)) ? null : isLoading && (isFiltering || group.checkCount !== 0) ? (
            <div className="p-4 space-y-2">
              {[...Array(3)].map((_, i) => (
                <Skeleton key={i} className="h-10 rounded-lg" />
              ))}
            </div>
          ) : (
            <div
              className="p-4 text-center text-sm text-muted-foreground"
              data-testid="group-empty"
            >
              <p>{t("noChecks")}</p>
              {!isFiltering && (
                <Link
                  to="/orgs/$org/checks/new"
                  params={{ org }}
                  search={newCheckSearchForGroup(group.slug)}
                  className="mt-1 inline-flex items-center gap-1 text-primary hover:underline"
                  data-testid="group-empty-new-check-link"
                >
                  {t("addCheckToGroup")}
                </Link>
              )}
            </div>
          )}
          {isLoading && !error && <LoadMoreSentinel onVisible={onLoadMore} />}
          {subGroups && (
            <div
              className="space-y-3 border-t bg-muted/30 p-2 sm:p-3 sm:pl-6"
              data-testid="group-subgroups"
            >
              {subGroups}
            </div>
          )}
        </div>
      )}
    </div>
  );
}

// Presentational: renders the ungrouped bucket from the page-level batched
// query. Hidden entirely whenever there is nothing ungrouped to show (once the
// stream has resolved) — regardless of whether that's because the org simply
// has no ungrouped checks, or because the active filters (search/status/
// labels/internal) narrowed the bucket to zero. An empty "Ungrouped Checks"
// heading, or a "no matches" placeholder under it, would just be noise; the
// group-hiding behavior above already gives the same "filtered to nothing"
// feedback by omission. See spec 2026-08-02-07.
function UngroupedChecksSection({
  org,
  checks,
  isLoading,
  error,
  onDeleteCheck,
  onChangeGroup,
  groups,
  checksByUid,
}: {
  org: string;
  checks: Check[];
  isLoading: boolean;
  error: unknown;
  onDeleteCheck: (uid: string) => void;
  onChangeGroup: (check: Check) => void;
  groups: CheckGroup[];
  checksByUid: Map<string, Check>;
}) {
  const { t } = useTranslation("checks");

  if (!isLoading && !error && checks.length === 0) {
    return null;
  }

  return (
    <div>
      <h3
        className="text-sm font-medium text-muted-foreground mb-2"
        data-testid="ungrouped-checks-heading"
      >
        {t("ungroupedChecks")}
      </h3>
      {/* Rows win over the loading branch, same as CheckGroupSection: keep any
       * loaded ungrouped rows visible while the stream continues, and treat an
       * empty bucket as loading (skeletons) until the stream drains. */}
      {error ? (
        <div className="p-4 text-sm text-destructive">
          {t("failedToLoadChecks")}
        </div>
      ) : checks.length > 0 ? (
        <ChecksTable checks={checks} org={org} onDelete={onDeleteCheck} onChangeGroup={onChangeGroup} groups={groups} checksByUid={checksByUid} elevated />
      ) : isLoading ? (
        <div className="space-y-2">
          {[...Array(3)].map((_, i) => (
            <Skeleton key={i} className="h-10 rounded-lg" />
          ))}
        </div>
      ) : null}
    </div>
  );
}

function ChecksIndexPage() {
  const { t } = useTranslation("checks");
  const { t: tc } = useTranslation("common");
  const { org } = Route.useParams();
  const aiChecksEnabled = useAIChecksEnabled();
  const {
    labels: labelsParam,
    status: statusParam,
    type: typeParam,
    groupBy: groupByParam,
    q: qParam,
    group: groupParam,
    view: viewParam,
    preview: previewParam,
    sample: sampleParam,
    template: templateParam,
    goneFromSource: goneFromSourceParam,
  } = Route.useSearch();
  const navigate = useNavigate({ from: Route.fullPath });
  const queryClient = useQueryClient();
  const { user } = useAuth();

  // Entitlements without ?with=usage: the over-limit banner needs only
  // `checksPerMinute`, which the server computes unconditionally, so the checks
  // list never pays for the full usage roll-up.
  const { data: entitlements } = useEntitlements(org);

  // Publications still open on a public page while the incident behind them has
  // recovered. Almost always empty; when it is not, this list is the wrong
  // thing to be reading and the banner says so (spec 2026-09-02-05).
  const stalePublications = useStalePublications(org);

  // Live updates: a `checks` hint (status transition, membership/config
  // change) invalidates both the flat ["checks", org] root and the infinite
  // ["checks", "infinite", org] root (see infiniteOrgRoot in
  // LiveEventsContext), so the list reflects transitions without a reload.
  // `results` hints deliberately no longer touch those roots — the
  // refetchInterval below covers the steady-state per-run cells instead.
  useLiveSubscription({ entity: "checks" });

  const {
    data: groups,
    isLoading: groupsLoading,
    error: groupsError,
    refetch: refetchGroups,
    isRefetching,
  } = useCheckGroups(org);

  // The filter bar's state (search, status, type, group, labels), shared with
  // the dashboard (spec 2026-12-18-12). The URL is the source of truth.
  const updateFiltersSearch = useCallback(
    (patch: ChecksFiltersSearch) => {
      void navigate({ search: (prev) => ({ ...prev, ...patch }), replace: true });
    },
    [navigate],
  );
  const filters = useChecksFilters({
    search: { q: qParam, status: statusParam, type: typeParam, labels: labelsParam, group: groupParam },
    update: updateFiltersSearch,
    groups,
    groupsLoading,
  });
  const {
    text: search,
    setText: setSearch,
    debouncedQuery: debouncedSearch,
    statusValues,
    typeValues,
    groupFilterUid,
    groupFilterUnknown,
    groupFilterPending,
    setGroupFilter,
  } = filters;

  // The view mode ("Group by: Groups / Host") is the page's primary
  // navigation, so — per this repo's convention (see web/dash0/AGENTS.md,
  // "A page's core navigation belongs in the URL", and jobs.index.tsx's
  // `tab`) — it lives in the URL search param `groupBy` and is read directly
  // via Route.useSearch(), with no local-state mirror: validateSearch already
  // normalizes it to a safe default ("groups") on every render, including the
  // first one on a deep link.
  const groupBy = groupByParam ?? "groups";
  const setGroupByMode = (mode: GroupByMode) => {
    void navigate({
      search: (prev) => ({ ...prev, groupBy: mode === "groups" ? undefined : mode }),
    });
  };

  const [internalFilter, setInternalFilter] = useState<string>("false");
  const [deleteCheckUid, setDeleteCheckUid] = useState<string | null>(null);
  // Set when the delete dialog closes because Confirm was clicked: the row is
  // about to unmount, so focus goes to the page heading rather than the
  // (soon-removed) row's ⋮ button.
  const deleteConfirmedRef = useRef(false);
  // Remember which row opened the dialog so onCloseAutoFocus can return focus
  // to that row's menu button after the dialog state is cleared.
  const deleteDialogUidRef = useRef<string | null>(null);
  const [showNewGroup, setShowNewGroup] = useState(false);
  const [newGroupName, setNewGroupName] = useState("");
  const [newGroupSlug, setNewGroupSlug] = useState("");
  const [newGroupParent, setNewGroupParent] = useState("");
  const [newGroupSlugError, setNewGroupSlugError] = useState<
    string | undefined
  >(undefined);
  const [changeGroupCheck, setChangeGroupCheck] = useState<Check | null>(null);
  // True when any of the five filter dimensions narrows the check list away
  // from its default view: free-text search, the status filter, the type
  // filter, the label filter, or a non-default internal-checks toggle
  // ("false" is the default, user-facing view — "true"/"all" are the
  // filtered ones). Drives hiding fully-filtered-out groups (and the
  // ungrouped section) and swapping group headers to show matching counts
  // instead of full-fleet counts. See spec 2026-08-02-07 (GitHub issue #171).
  const isFiltering =
    Boolean(debouncedSearch) ||
    statusValues.length > 0 ||
    typeValues.length > 0 ||
    Boolean(labelsParam) ||
    Boolean(groupParam) ||
    Boolean(sampleParam) ||
    Boolean(goneFromSourceParam) ||
    internalFilter !== "false";

  // "Reset" only tracks the four facet filters (status, type, labels, scope).
  // Search and groupBy are deliberately left out: they are not filters the
  // Reset button clears (spec 2026-09-30-02).
  const hasActiveFacets =
    statusValues.length > 0 ||
    typeValues.length > 0 ||
    Boolean(labelsParam) ||
    Boolean(groupParam) ||
    Boolean(sampleParam) ||
    Boolean(goneFromSourceParam) ||
    internalFilter !== "false";
  const resetFilters = () => {
    setInternalFilter("false");
    void navigate({
      search: (prev) => ({
        ...prev,
        status: undefined,
        type: undefined,
        labels: undefined,
        group: undefined,
        sample: undefined,
        goneFromSource: undefined,
      }),
      replace: true,
    });
  };

  // Explicit row selection (spec 2026-11-21-03): kept across pagination.
  const [selectedUids, setSelectedUids] = useState<Set<string>>(() => new Set());

  // Page shortcuts (spec 2026-11-25-06). Esc is layered: Radix layers and the
  // Cmd+K menu consume it first (defaultPrevented), then the search box
  // (clear, then blur), then the row selection (solidping-business#152), then
  // the facet reset. Search text is kept by the reset.
  const searchInputRef = useRef<HTMLInputElement>(null);
  useHotkey(
    "Escape",
    (e) => {
      const input = searchInputRef.current;
      if (input && e.target === input) {
        if (search) setSearch("");
        else input.blur();
        return;
      }
      if (isEditableTarget(e.target)) return;
      if (selectedUids.size > 0) {
        setSelectedUids(new Set());
        return;
      }
      if (hasActiveFacets) resetFilters();
    },
    { allowInEditable: true },
  );
  useHotkey(
    "/",
    () => searchInputRef.current?.focus(),
    { preventDefault: true },
  );
  useHotkey("n", () => {
    void navigate({ to: "/orgs/$org/checks/new", params: { org }, search: newCheckSearchForGroup(undefined) });
  });

  // Group rail (issue 154, step 2): wide screens only, and only once the org
  // has groups. Hidden/shown is a per-browser preference.
  const [groupRailHidden, setGroupRailHidden] = useGroupRailHidden();
  const hasGroups = (groups?.length ?? 0) > 0;
  const showGroupRail = hasGroups && !groupRailHidden;

  // Split view (issue 154, step 3): opt-in, in the URL (?view=split, and the
  // previewed check in ?preview=), wide screens only. A phone that opens such
  // a URL gets the plain list, and a row still opens the check page.
  const isWide = useMediaQuery("(min-width: 1024px)");
  const splitActive = viewParam === "split" && isWide;
  const setSplitView = (on: boolean) => {
    writeSplitPreference(on);
    void navigate({
      search: (prev) => ({ ...prev, view: on ? "split" : undefined, preview: on ? prev.preview : undefined }),
      replace: true,
    });
  };
  // Latest preview, ahead of the URL: J pressed twice in a row steps twice
  // even before the router has re-rendered with the first step.
  const previewRef = useRef(previewParam);
  useEffect(() => {
    previewRef.current = previewParam;
  }, [previewParam]);
  const setPreview = useCallback(
    (uid: string | undefined) => {
      previewRef.current = uid;
      void navigate({ search: (prev) => ({ ...prev, preview: uid }), replace: true });
    },
    [navigate],
  );
  // The choice sticks per browser: a plain visit to the page (no ?view=)
  // reopens split view when it was left on.
  const splitSeeded = useRef(false);
  useEffect(() => {
    if (splitSeeded.current) return;
    splitSeeded.current = true;
    if (viewParam === undefined && readSplitPreference()) {
      void navigate({ search: (prev) => ({ ...prev, view: "split" }), replace: true });
    }
  }, [viewParam, navigate]);
  const checksPreview = useMemo<ChecksPreview>(
    () => ({ active: splitActive, previewUid: previewParam, select: setPreview }),
    [splitActive, previewParam, setPreview],
  );
  // J / K move the preview down / up the rows in the order they are shown
  // (collapsed groups skipped), and keep the row in view.
  const stepPreviewRow = (step: 1 | -1) => {
    const rows = Array.from(document.querySelectorAll<HTMLElement>('[data-testid="check-row"][data-check-uid]'));
    const uids = rows.filter((row) => row.offsetParent !== null).map((row) => row.dataset.checkUid as string);
    const next = stepPreview(uids, previewRef.current, step);
    if (!next || next === previewRef.current) return;
    setPreview(next);
    rows.find((row) => row.dataset.checkUid === next)?.scrollIntoView({ block: "nearest" });
  };
  useHotkey("j", () => stepPreviewRow(1), { enabled: splitActive });
  useHotkey("k", () => stepPreviewRow(-1), { enabled: splitActive });

  // Only fetched for the group-header escalation indicator (name/silent
  // lookup) — a small, already-cached list shared with the check form.
  const { data: escalationPolicies } = useEscalationPolicies(org);
  const escalationPolicyByUid = useMemo(() => {
    const map = new Map<string, EscalationPolicy>();
    for (const p of escalationPolicies ?? []) map.set(p.uid, p);
    return map;
  }, [escalationPolicies]);

  // Single page-level infinite query — replaces the former per-group N+1
  // fan-out (one useInfiniteChecks per CheckGroupSection plus one for the
  // ungrouped section). Every row comes from this one query and is bucketed by
  // checkGroupUid client-side, so a live-hint invalidation refreshes exactly
  // one query per tick instead of (groups + 1). Its key
  // ["checks", "infinite", org, options] still matches handleRefresh, the
  // change-group flow, and the infiniteOrgRoot("checks") live predicate.
  // See spec 2026-07-17-02.
  const {
    data: checksData,
    isLoading: checksLoading,
    error: checksError,
    fetchNextPage,
    hasNextPage,
    isFetchingNextPage,
  } = useInfiniteChecks(org, {
    // `discovery` marks the rows gone from their source (spec 2026-12-19-04).
    with: "last_result,discovery",
    q: debouncedSearch || undefined,
    internal: internalFilter,
    sample: sampleParam ? "true" : undefined,
    template: templateParam ? "true" : undefined,
    goneFromSource: goneFromSourceParam ? "true" : undefined,
    labels: labelsParam,
    checkGroupUid: groupFilterUid,
    // Pass the raw URL params through untouched, not the leniently-parsed
    // statusValues/typeValues used for the popover's checked state: an
    // unknown ?status= token must still reach the backend and 400 (covered
    // by the list error state) rather than silently vanish from the request.
    status: statusParam,
    type: typeParam,
    limit: 100,
    // Load the stream in the exact order the page renders it, so the top of
    // the page fills first instead of arriving in unrelated created_at order:
    // "group" sortOrder asc / ungrouped last in Groups mode, "targetHost"
    // ascending / no-host last in Host mode. Distinct sort values give the two
    // modes distinct query-cache entries (the queryKey includes this options
    // object), so switching modes is a normal cache miss/hit, not a manual reset.
    sort: groupBy === "host" ? "targetHost" : "group",
  }, {
    // A `results` live hint no longer invalidates this list (spec
    // 2026-08-09-07 — it fired continuously and made one open tab worth ~0.5
    // whole-list refetches per second). Status transitions still arrive as
    // "checks" hints; this poll is what keeps the per-run cells (status dot,
    // latency) fresh in between, bounded by one interval.
    refetchInterval: CHECKS_LIST_POLL_MS,
    enabled: !groupFilterPending,
  });

  // A bucket that is still empty must read as *loading*, never as an empty
  // state, as long as the page-level stream can still deliver more rows
  // (initial load, or a not-yet-fetched later page). Folded into each section's
  // `isLoading` prop so a not-yet-reached group shows skeletons — never the
  // false "No checks" — until the stream is fully drained.
  const checksStreaming = checksLoading || hasNextPage || isFetchingNextPage;

  // Bucket loaded checks by group. Ungrouped = falsy checkGroupUid (matches the
  // server's checkGroupUid=none semantics). Order within a bucket follows the
  // server's page order; group *section* order stays driven by the groups list
  // (sortOrder), so bucketing is order-independent. Group count badges keep
  // coming from group.checkCount (independent of the loaded page), so a
  // partially-loaded group still shows its true total.
  const { checksByGroup, ungroupedChecks, checksByUid } = useMemo(() => {
    const byGroup = new Map<string, Check[]>();
    const ungrouped: Check[] = [];
    // Every check loaded on this page (any type, any group), keyed by uid —
    // lets a tunneled check's row resolve its bastion's name without a new
    // request, since the bastion (an SSH check) is loaded on this same page.
    const byUid = new Map<string, Check>();
    for (const page of checksData?.pages ?? []) {
      for (const check of page.data ?? []) {
        byUid.set(check.uid, check);
        if (check.checkGroupUid) {
          const bucket = byGroup.get(check.checkGroupUid);
          if (bucket) bucket.push(check);
          else byGroup.set(check.checkGroupUid, [check]);
        } else {
          ungrouped.push(check);
        }
      }
    }
    return { checksByGroup: byGroup, ungroupedChecks: ungrouped, checksByUid: byUid };
  }, [checksData]);

  // Region outage banner (spec 2026-09-25-03): which loaded checks run from a
  // region the server holds as offline. react-query dedupes useRegions with
  // every other page that reads it.
  const { data: regionsData } = useRegions(org);
  const loadedChecks = useMemo(() => Array.from(checksByUid.values()), [checksByUid]);
  // How far the sort=group stream has got: a group the stream already moved
  // past is final, so its empty bucket shows "No checks", never skeletons.
  const checksFrontier = useMemo(
    () => streamFrontier(loadedChecks, groups ?? []),
    [loadedChecks, groups],
  );

  // Result count (spec 2026-09-30-02). The org-wide total comes from the
  // existing /checks/stats aggregate (non-internal, non-deleted: exactly the
  // default list), so no group's checkCount is summed and no new endpoint is
  // needed. It is only a valid denominator while the scope is the default: an
  // internal/all scope shows checks the aggregate does not count, so then only
  // "N checks" is shown. Unfiltered, the loaded list IS the total. Hidden while
  // the stream is still climbing, so the number never counts up on screen.
  const { data: checkStats } = useCheckStatsCounts(org, { refetchInterval: 30_000 });

  // The group rail's built-in counters (issue 1617). "All checks" reuses the
  // unfiltered stats above — the same number the list shows unfiltered. The
  // "Ungrouped" one needs its own scope: checkGroupUid "none" is the server's
  // ungrouped filter (the same one ?group=none drives), and `total` (enabled
  // and disabled, non-internal) is what clicking the entry shows — unlike the
  // group badges, which count enabled members only via memberStatusCounts.
  // Gated on the rail's show condition; the rail is CSS-hidden below lg but
  // the query is one cheap GROUP BY, so the guard stays the boolean, not a
  // media query. Same refetch cadence as the unfiltered stats above.
  const { data: ungroupedStats } = useCheckStatsCounts(org, {
    enabled: showGroupRail,
    refetchInterval: 30_000,
    filter: { checkGroupUid: "none" },
  });
  const resultCountText = (() => {
    if (checksStreaming) return null;
    const shown = loadedChecks.length;
    if (!isFiltering) return t("resultCount", { count: shown });
    if (internalFilter === "false" && typeof checkStats?.total === "number") {
      return t("resultCountFiltered", { shown, count: checkStats.total });
    }
    return t("resultCount", { count: shown });
  })();

  // Host-mode bucketing (spec 2026-08-01-04): every loaded check bucketed by
  // its derived targetHost, section order following first-appearance in the
  // sort=targetHost stream (already host-ascending, so sections fill top to
  // bottom as pages load) with the null (no derivable host) bucket forced to
  // the end regardless — belt-and-suspenders alongside the server's own
  // nulls-last ordering, since this is purely a client-side view with no
  // server-side identity of its own.
  const hostBuckets = useMemo(() => {
    const buckets = new Map<string | null, Check[]>();
    for (const page of checksData?.pages ?? []) {
      for (const check of page.data ?? []) {
        const key = check.targetHost ?? null;
        const bucket = buckets.get(key);
        if (bucket) bucket.push(check);
        else buckets.set(key, [check]);
      }
    }

    const entries = Array.from(buckets.entries());
    const withHost = entries.filter(([key]) => key !== null);
    const noHost = entries.find(([key]) => key === null);
    return noHost ? [...withHost, noHost] : withHost;
  }, [checksData]);

  // Same guard for the per-group sentinels of expanded, unsettled groups.
  const loadMoreChecks = useCallback(() => {
    if (hasNextPage && !isFetchingNextPage) fetchNextPage();
  }, [fetchNextPage, hasNextPage, isFetchingNextPage]);

  // One page-level infinite-scroll sentinel (below the last section) instead of
  // one IntersectionObserver per group section.
  const sentinelRef = useRef<HTMLDivElement>(null);
  const handleObserver = useCallback(
    (entries: IntersectionObserverEntry[]) => {
      const [entry] = entries;
      if (entry.isIntersecting && hasNextPage && !isFetchingNextPage) {
        fetchNextPage();
      }
    },
    [fetchNextPage, hasNextPage, isFetchingNextPage]
  );
  useEffect(() => {
    const el = sentinelRef.current;
    if (!el) return;
    // rootMargin ~two viewports so the next page starts loading well before
    // the sentinel scrolls into view — draining self-chains (the effect
    // re-runs when handleObserver's identity flips on isFetchingNextPage).
    const observer = new IntersectionObserver(handleObserver, {
      rootMargin: "1200px 0px",
      threshold: 0,
    });
    observer.observe(el);
    return () => observer.disconnect();
  }, [handleObserver]);

  // Import flow: a source picker (SolidPing export, or one of the third-party
  // converters) feeds the same dry-run preview dialog before anything is
  // applied. The Better Stack token lives in component state for the duration
  // of the import only — it is never persisted here or server-side.
  const [importOpen, setImportOpen] = useState(false);
  const [autoPlacementOpen, setAutoPlacementOpen] = useState(false);
  const [setRegionsOpen, setSetRegionsOpen] = useState(false);
  const [moveGroupOpen, setMoveGroupOpen] = useState(false);
  const [setPeriodOpen, setSetPeriodOpen] = useState(false);
  const [bulkDeleteOpen, setBulkDeleteOpen] = useState(false);
  const [bulkDisableOpen, setBulkDisableOpen] = useState(false);
  const [bulkEnableOpen, setBulkEnableOpen] = useState(false);
  // The row last clicked without shift: the start of a shift-click range.
  const selectionAnchorRef = useRef<string | undefined>(undefined);
  const selection = useMemo(
    () => ({
      selected: selectedUids,
      toggle: (uid: string) => {
        selectionAnchorRef.current = uid;
        setSelectedUids((current) => {
          const next = new Set(current);
          if (next.has(uid)) {
            next.delete(uid);
          } else {
            next.add(uid);
          }
          return next;
        });
      },
      selectRange: (uid: string) => {
        const anchor = selectionAnchorRef.current;
        if (!anchor || anchor === uid) return false;
        const range = uidRange(renderedCheckRowUids(), anchor, uid);
        if (range.length === 0) return false;
        const selected = selectedUids.has(anchor);
        setSelectedUids((current) => {
          const next = new Set(current);
          range.forEach((r) => (selected ? next.add(r) : next.delete(r)));
          return next;
        });
        selectionAnchorRef.current = uid;
        return true;
      },
      setMany: (uids: string[], selected: boolean) =>
        setSelectedUids((current) => {
          const next = new Set(current);
          uids.forEach((uid) => (selected ? next.add(uid) : next.delete(uid)));
          return next;
        }),
    }),
    [selectedUids],
  );
  const selectedList = useMemo(() => Array.from(selectedUids), [selectedUids]);
  // Which selected checks "Disable" and "Enable" would change. The selection
  // survives a filter change, so the state of every check the page has loaded
  // is remembered, not only of the ones on screen (derived during render: the
  // list's refetches keep it current).
  const [seen, setSeen] = useState(() => ({ checks: loadedChecks, enabled: rememberEnabled(new Map(), loadedChecks) }));
  if (seen.checks !== loadedChecks) {
    setSeen({ checks: loadedChecks, enabled: rememberEnabled(seen.enabled, loadedChecks) });
  }
  const { enabled: selectedEnabled, disabled: selectedDisabled } = useMemo(
    () => splitByEnabled(selectedList, seen.enabled),
    [selectedList, seen.enabled],
  );
  // A bulk action applied: the selection must not outlive it, or the next
  // action would silently cover the checks it already moved or changed.
  const clearSelection = useCallback(() => setSelectedUids(new Set()), []);
  // The selection bar is fixed to the bottom of the screen, over the page's
  // own column: it follows the column's edges as the sidebar opens or folds.
  const hasSelection = selectedList.length > 0;
  const pageRef = useRef<HTMLDivElement>(null);
  const [barEdges, setBarEdges] = useState<{ left: number; width: number } | null>(null);
  useEffect(() => {
    const page = pageRef.current;
    if (!hasSelection || !page) return;
    const update = () => {
      const rect = page.getBoundingClientRect();
      setBarEdges({ left: rect.left, width: rect.width });
    };
    update();
    const observer = new ResizeObserver(update);
    observer.observe(page);
    window.addEventListener("resize", update);
    return () => {
      observer.disconnect();
      window.removeEventListener("resize", update);
    };
  }, [hasSelection]);
  const [importSource, setImportSource] = useState<ImportSourceId>("solidping");
  const [importText, setImportText] = useState("");
  const [importToken, setImportToken] = useState("");
  const [importFileName, setImportFileName] = useState("");
  const [importPreview, setImportPreview] = useState<ImportPreview | null>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);

  const deleteCheck = useDeleteCheck(org);
  const createGroup = useCreateCheckGroup(org);
  const newGroupSlugPreview = useCheckGroupSlugPreview(
    org,
    newGroupName,
    newGroupSlug,
  );
  const importChecks = useImportChecks(org);
  const convertChecks = useConvertChecks(org);

  const openDeleteDialog = (uid: string) => {
    deleteDialogUidRef.current = uid;
    deleteConfirmedRef.current = false;
    setDeleteCheckUid(uid);
  };

  const handleDeleteCheck = async () => {
    if (!deleteCheckUid) return;
    try {
      await deleteCheck.mutateAsync(deleteCheckUid);
      toast.success(t("toast.deleted"));
      setDeleteCheckUid(null);
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t("toast.deleteFailed"));
    }
  };

  const closeNewGroupDialog = () => {
    setShowNewGroup(false);
    setNewGroupName("");
    setNewGroupSlug("");
    setNewGroupParent("");
    setNewGroupSlugError(undefined);
  };

  // "New group" while a group is displayed (?group=) proposes it as the
  // parent, when it can hold one more level.
  const openNewGroupDialog = () => {
    const displayed = groupFilterUid && groupFilterUid !== "none" ? groupFilterUid : "";
    const canParent = displayed !== "" && allowedParents(groups ?? []).some((g) => g.uid === displayed);
    setNewGroupParent(canParent ? displayed : "");
    setShowNewGroup(true);
  };

  const handleCreateGroup = async () => {
    if (!newGroupName.trim()) return;
    const trimmedSlug = newGroupSlug.trim();
    if (trimmedSlug && !groupSlugRegex.test(trimmedSlug)) {
      setNewGroupSlugError(t("dialog.groupSlugInvalid"));
      return;
    }
    try {
      const created = await createGroup.mutateAsync({
        name: newGroupName.trim(),
        // Untouched and empty keeps sending nothing so the server derives
        // the slug from the name, exactly like before this field existed.
        ...(trimmedSlug ? { slug: trimmedSlug } : {}),
        ...(newGroupParent ? { parentUid: newGroupParent } : {}),
      });
      toast.success(t("toast.groupCreated"));
      closeNewGroupDialog();
      // Under a group filter the new, empty group would be filtered out and
      // impossible to find: show it instead.
      if (groupParam && created?.slug) {
        // Refresh the groups first, or the new slug reads as unknown.
        await queryClient.invalidateQueries({ queryKey: ["checkGroups", org] });
        setGroupFilter(created.slug);
      }
    } catch (err) {
      const fieldMessage = getApiErrorField(err, "slug");
      if (fieldMessage && err instanceof ApiError) {
        setNewGroupSlugError(
          err.message.toLowerCase().includes("already exists")
            ? t("dialog.groupSlugTaken")
            : t("dialog.groupSlugInvalid"),
        );
      } else {
        toast.error(err instanceof ApiError ? err.message : t("toast.groupCreateFailed"));
      }
    }
  };

  // Nested check groups (spec 2026-12-08-02): sections render as a tree,
  // each group's sub-groups inside its own section. While filtering, a group
  // shows when it or any sub-group has a matching loaded check (see
  // isGroupSectionVisible), so a match deep in the tree keeps its parents.
  const groupTree = useMemo(() => groupChildren(groups ?? []), [groups]);
  const isGroupTreeVisible = (uid: string, seen = new Set<string>()): boolean => {
    if (seen.has(uid)) return false;
    seen.add(uid);
    // The group named by ?group= always shows, even empty: it is the one
    // the user asked to see (and a group just created lands there).
    if (uid === groupFilterUid) return true;
    if (isGroupSectionVisible(checksByGroup.get(uid)?.length ?? 0, isFiltering)) return true;
    return (groupTree.get(uid) ?? []).some((child) => isGroupTreeVisible(child.uid, seen));
  };
  const renderGroupSections = (parentUid: string, depth = 0): ReactNode => {
    // The server caps nesting at three levels; the bound only guards the
    // recursion against a malformed list.
    if (depth > 3) return null;
    const siblings = groupTree.get(parentUid) ?? [];
    const visible = siblings
      .map((group, idx) => ({ group, idx }))
      .filter(({ group }) => isGroupTreeVisible(group.uid));
    if (visible.length === 0) return null;
    return visible.map(({ group, idx }) => (
      <CheckGroupSection
        key={group.uid}
        group={group}
        org={org}
        checks={checksByGroup.get(group.uid) ?? []}
        isLoading={!isGroupBucketSettled(group, checksFrontier, checksStreaming)}
        onLoadMore={loadMoreChecks}
        error={checksError}
        search={debouncedSearch}
        isFiltering={isFiltering}
        isFirst={idx === 0}
        isLast={idx === siblings.length - 1}
        onMoveUp={() => handleMoveGroup(group, "up", siblings)}
        onMoveDown={() => handleMoveGroup(group, "down", siblings)}
        onDeleteCheck={openDeleteDialog}
        onChangeGroup={setChangeGroupCheck}
        groups={groups || []}
        checksByUid={checksByUid}
        escalationPolicyByUid={escalationPolicyByUid}
        onFilterGroup={setGroupFilter}
        filterActive={groupParam === group.slug}
        forceExpanded={Boolean(groupParam)}
        hasSubGroups={(groupTree.get(group.uid)?.length ?? 0) > 0}
        subGroups={renderGroupSections(group.uid, depth + 1)}
      />
    ));
  };

  const handleMoveGroup = async (
    group: CheckGroup,
    direction: "up" | "down",
    siblings: CheckGroup[],
  ) => {
    // Reordering moves a group among its siblings only: sub-groups keep their
    // parent, and the sortOrder swap stays inside that sibling list.
    const idx = siblings.findIndex((g) => g.uid === group.uid);
    const swapIdx = direction === "up" ? idx - 1 : idx + 1;
    if (idx < 0 || swapIdx < 0 || swapIdx >= siblings.length) return;

    // Set sort_order to the neighbor's value to trigger backend normalization
    const targetOrder = siblings[swapIdx].sortOrder;
    const newOrder = direction === "up" ? targetOrder - 1 : targetOrder + 1;

    try {
      await apiFetch(`/api/v1/orgs/${org}/check-groups/${group.uid}`, {
        method: "PATCH",
        body: JSON.stringify({ sortOrder: newOrder }),
      });
      queryClient.invalidateQueries({ queryKey: ["checkGroups", org] });
    } catch {
      toast.error(t("toast.reorderFailed"));
    }
  };

  const handleExport = async () => {
    try {
      const token = localStorage.getItem("solidping_session_token");
      const response = await fetch(`/api/v1/orgs/${org}/checks/export`, {
        headers: token ? { Authorization: `Bearer ${token}` } : {},
      });
      if (!response.ok) throw new Error("Export failed");
      const blob = await response.blob();
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `solidping-checks-${org}.json`;
      a.click();
      URL.revokeObjectURL(url);
      toast.success(t("toast.exportSuccess"));
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t("toast.exportFailed"));
    }
  };

  const openImportDialog = () => {
    setImportSource("solidping");
    setImportText("");
    setImportToken("");
    setImportFileName("");
    setImportOpen(true);
  };

  const closeImportDialog = () => {
    setImportOpen(false);
    setImportText("");
    // Never keep the Better Stack credential around after the dialog closes.
    setImportToken("");
    setImportFileName("");
  };

  const handleImportFile = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    try {
      setImportText(await file.text());
      setImportFileName(file.name);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t("toast.parseFailed"));
    }
    // Reset file input so the same file can be re-selected
    if (fileInputRef.current) fileInputRef.current.value = "";
  };

  // Runs the import (dry run first, then for real on confirm) for whichever
  // source is selected. Returns the normalized preview shape.
  const runImport = async (dryRun: boolean): Promise<ImportPreview> => {
    if (importSource === "solidping") {
      // Sent as raw text: /checks/import parses JSON *and* YAML server-side, so
      // parsing here would narrow the accepted formats to JSON only.
      const result = await importChecks.mutateAsync({ body: importText, dryRun });
      return {
        source: importSource,
        created: result.created,
        updated: result.updated,
        errors: result.errors,
        warnings: [],
      };
    }

    const useToken =
      importSource === "betterstack" ||
      (TOKEN_AND_PAYLOAD_SOURCES.includes(importSource) && importToken.trim() !== "");
    const body = useToken ? JSON.stringify({ token: importToken.trim() }) : importText;
    const result = await convertChecks.mutateAsync({
      source: importSource as ConvertSource,
      body,
      dryRun,
    });
    return {
      source: importSource,
      created: result.created,
      updated: result.updated,
      errors: result.errors,
      warnings: result.warnings ?? [],
    };
  };

  const handleImportPreview = async () => {
    try {
      setImportPreview(await runImport(true));
      setImportOpen(false);
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t("toast.parseFailed"));
    }
  };

  const handleImportConfirm = async () => {
    if (!importPreview) return;
    try {
      const result = await runImport(false);
      toast.success(t("toast.importSuccess", { count: result.created + result.updated, created: result.created, updated: result.updated }));
      setImportPreview(null);
      closeImportDialog();
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t("toast.importFailed"));
    }
  };

  const handleRefresh = () => {
    refetchGroups();
    queryClient.invalidateQueries({ queryKey: ["checks", "infinite", org] });
  };

  const allVisibleSelected =
    loadedChecks.length > 0 && loadedChecks.every((check) => selectedUids.has(check.uid));
  const toggleSelectAllVisible = () =>
    setSelectedUids((current) => {
      const next = new Set(current);
      if (allVisibleSelected) {
        loadedChecks.forEach((check) => next.delete(check.uid));
      } else {
        loadedChecks.forEach((check) => next.add(check.uid));
      }
      return next;
    });

  return (
    <ChecksSelectionContext.Provider value={selection}>
    <ChecksPreviewContext.Provider value={checksPreview}>
    <div ref={pageRef} className={hasSelection ? "space-y-6 pb-36 sm:pb-24" : "space-y-6"}>
      <PageHeader
        icon={ListChecks}
        title={t("title")}
        description={t("subtitle")}
        actions={
          <>
            {/* Icon-only below sm: square like the "…" menu, so the four
                actions fit one row on a phone and the menu stays at its end. */}
            <Button variant="outline" className="w-9 px-0 sm:w-auto sm:px-4" onClick={openNewGroupDialog} data-testid="new-group-button" aria-label={t("newGroup")}>
              <FolderPlus className="sm:mr-2 h-4 w-4" />
              <span className="hidden sm:inline">{t("newGroup")}</span>
            </Button>
            <Link to="/orgs/$org/checks/new" params={{ org }} search={{ checkType: undefined, checkPeriod: undefined, checkName: undefined, checkSlug: undefined, httpUrl: undefined, httpMethod: undefined, host: undefined, port: undefined, url: undefined, domain: undefined, username: undefined, database: undefined, expectedStatus: undefined, timeout: undefined, label: undefined, region: undefined, group: undefined, confirmationPeriod: undefined, recoveryPeriod: undefined, section: undefined }}>
              {/* The page's primary action keeps its label on a phone: the
                  actions have their own row there, so there is room. */}
              <Button data-testid="new-check-button">
                <Plus className="h-4 w-4" />
                {t("newCheck")}
              </Button>
            </Link>
            {/* "Describe it" (spec 2026-10-03-07): only when the server has an AI provider. */}
            {aiChecksEnabled && (
              <Button variant="outline" className="w-9 px-0 sm:w-auto sm:px-4" asChild data-testid="describe-check-button" aria-label={t("ai.describeButton")}>
                <Link to="/orgs/$org/checks/describe" params={{ org }}>
                  <Sparkles className="sm:mr-2 h-4 w-4" />
                  <span className="hidden sm:inline">{t("ai.describeButton")}</span>
                </Link>
              </Button>
            )}
            {/*
              Org-level tools run a few times a year, so they sit behind one
              menu instead of four equal-weight buttons (spec 2026-09-30-02).
              Scheduling (spec 2026-08-26-04) edits one field across many
              checks; it stays reachable whether or not the org is over its cap.
              The automatic-placement dialog is mounted outside this menu (below)
              so closing the menu does not unmount it.
              ml-auto: on a phone too narrow for one row, the menu wraps to the
              right end of the next row, never alone at its left.
            */}
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button
                  variant="outline"
                  size="icon"
                  className="ml-auto"
                  aria-label={t("detail.moreActions")}
                  data-testid="checks-more-actions"
                >
                  <Ellipsis className="h-4 w-4" />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                <DropdownMenuItem onSelect={openImportDialog} data-testid="import-button">
                  <Upload className="mr-2 h-4 w-4" />
                  {t("importChecks")}
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={() => void handleExport()} data-testid="export-button">
                  <Download className="mr-2 h-4 w-4" />
                  {t("exportChecks")}
                </DropdownMenuItem>
                <DropdownMenuSeparator />
                <DropdownMenuItem asChild>
                  <Link to="/orgs/$org/checks/scheduling" params={{ org }} data-testid="scheduling-link">
                    <CalendarClock className="mr-2 h-4 w-4" />
                    {t("scheduling.title")}
                  </Link>
                </DropdownMenuItem>
                {/* Bulk "Switch to automatic placement" (spec 2026-09-25-06). */}
                <DropdownMenuItem
                  onSelect={() => setAutoPlacementOpen(true)}
                  data-testid="auto-placement-button"
                >
                  <Shuffle className="mr-2 h-4 w-4" />
                  {t("autoPlacement.button")}…
                </DropdownMenuItem>
                {/* Bulk "Set regions" on the filtered list (spec 2026-11-05-01). */}
                <DropdownMenuItem
                  onSelect={() => setSetRegionsOpen(true)}
                  data-testid="set-regions-button"
                >
                  <Shuffle className="mr-2 h-4 w-4" />
                  {t("setRegions.button")}…
                </DropdownMenuItem>
                <DropdownMenuSeparator />
                <DropdownMenuItem asChild>
                  <a href="https://docs.solidping.io/features/check-types" target="_blank" rel="noreferrer" data-testid="check-types-docs-link">
                    <BookOpen className="mr-2 h-4 w-4" />
                    {t("checkTypesDocs")}
                  </a>
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </>
        }
        className="flex-wrap"
      />
      <AutoPlacementBulkDialog
        org={org}
        checkUids={selectedList.length > 0 ? selectedList : undefined}
        open={autoPlacementOpen}
        onOpenChange={setAutoPlacementOpen}
      />
      <SetRegionsBulkDialog
        org={org}
        checkUids={selectedList.length > 0 ? selectedList : undefined}
        filters={{
          q: debouncedSearch || undefined,
          internal: internalFilter,
          sample: sampleParam ? "true" : undefined,
          labels: labelsParam,
          status: statusParam,
          type: typeParam,
        }}
        open={setRegionsOpen}
        onOpenChange={setSetRegionsOpen}
        onApplied={clearSelection}
      />
      <MoveGroupBulkDialog
        org={org}
        checkUids={selectedList}
        open={moveGroupOpen}
        onOpenChange={setMoveGroupOpen}
        onApplied={clearSelection}
      />
      <SetPeriodBulkDialog
        org={org}
        checkUids={selectedList}
        open={setPeriodOpen}
        onOpenChange={setSetPeriodOpen}
        onApplied={clearSelection}
      />
      <SetEnabledBulkDialog
        org={org}
        enabled={false}
        checkUids={selectedEnabled}
        alreadyCount={selectedDisabled.length}
        open={bulkDisableOpen}
        onOpenChange={setBulkDisableOpen}
        onApplied={clearSelection}
      />
      <SetEnabledBulkDialog
        org={org}
        enabled
        checkUids={selectedDisabled}
        alreadyCount={selectedEnabled.length}
        open={bulkEnableOpen}
        onOpenChange={setBulkEnableOpen}
        onApplied={clearSelection}
      />
      <DeleteBulkDialog
        org={org}
        checkUids={selectedList}
        open={bulkDeleteOpen}
        onOpenChange={setBulkDeleteOpen}
        onDeleted={(deleted) =>
          setSelectedUids((current) => {
            const next = new Set(current);
            deleted.forEach((uid) => next.delete(uid));
            return next;
          })
        }
      />


      {/*
        Directly under the header, above the filters: the gaps this explains are
        in the rows below, and an org has to see the cause before it starts
        hunting broken checks.
      */}
      <CheckRateLimitBanner
        org={org}
        checksPerMinute={entitlements?.checksPerMinute}
        upgradeUrl={entitlements?.upgradeUrl}
        showUsageLink
      />

      {/*
        First-boot samples (spec 2026-12-16-22): what they are, and one
        button to remove them or to keep them.
      */}
      <div className="flex flex-wrap items-center justify-end gap-x-4 gap-y-2">
        <ChecksGoneFromSourceFilter
          active={!!goneFromSourceParam}
          onToggle={() =>
            void navigate({
              search: (prev) => ({ ...prev, goneFromSource: goneFromSourceParam ? undefined : true }),
              replace: true,
            })
          }
        />
        <ChecksTemplatesLink
          active={!!templateParam}
          onToggle={() =>
            void navigate({
              search: (prev) => ({ ...prev, template: templateParam ? undefined : true }),
              replace: true,
            })
          }
        />
      </div>

      <ChecksSamplesSection
        org={org}
        samplesCount={checkStats?.samples ?? 0}
        filterActive={!!sampleParam}
        onToggleFilter={() =>
          void navigate({
            search: (prev) => ({ ...prev, sample: sampleParam ? undefined : true }),
            replace: true,
          })
        }
      />

      {/*
        This list is where an operator lands when the wallboard goes amber. If
        the amber comes from a status-page entry rather than a check, an
        all-green list here is the most misleading thing we could show them
        (spec 2026-09-02-05).
      */}
      <StalePublicationsBanner org={org} stale={stalePublications} />

      {/*
        A dark region explains every "No data" row it strands, so it sits with
        the other page-level causes, above the filters (spec 2026-09-25-03).
      */}
      <ChecksRegionOutageBanner org={org} checks={loadedChecks} regions={regionsData?.regions} />

      <div className="lg:flex lg:items-start lg:gap-3">
      {showGroupRail && (
        <CheckGroupRail
          groups={groups ?? []}
          selected={groupParam}
          onSelect={setGroupFilter}
          onHide={() => setGroupRailHidden(true)}
          allCount={checkStats?.total}
          ungroupedCount={ungroupedStats?.total}
          className="hidden lg:block"
        />
      )}
      <div
        className="min-w-0 flex-1 space-y-6"
        data-testid="checks-list-column"
      >
      <ChecksFilterBar
        org={org}
        filters={filters}
        searchInputRef={searchInputRef}
        leading={
          <>
            {hasGroups && groupRailHidden && (
              <Button
                variant="outline"
                size="icon"
                className="hidden h-8 w-8 lg:inline-flex"
                onClick={() => setGroupRailHidden(false)}
                aria-label={t("groupRail.show")}
                title={t("groupRail.show")}
                data-testid="check-group-rail-show"
              >
                <PanelLeftOpen className="h-4 w-4" />
              </Button>
            )}
            <Checkbox
              checked={allVisibleSelected}
              onCheckedChange={toggleSelectAllVisible}
              disabled={loadedChecks.length === 0}
              aria-label={t("bulkSelection.selectAll")}
              data-testid="checks-select-all"
            />
          </>
        }
        extraFilters={
          user?.isSuperAdmin && <ScopeFilter value={internalFilter} onChange={setInternalFilter} />
        }
        labelInternal={internalFilter}
        showReset={hasActiveFacets}
        onReset={resetFilters}
        trailing={
          <div className="flex shrink-0 items-center gap-2 sm:ml-auto">
            {resultCountText && (
              <span
                className="hidden whitespace-nowrap text-sm text-muted-foreground sm:inline"
                data-testid="checks-result-count"
              >
                {resultCountText}
              </span>
            )}
            <SegmentedControl
              size="md"
              value={groupBy}
              onValueChange={setGroupByMode}
              aria-label={t("groupBy.label")}
              options={[
                {
                  value: "groups",
                  label: (
                    <>
                      <Folder className="h-4 w-4" />
                      <span className="hidden sm:inline">{t("groupBy.byGroup")}</span>
                    </>
                  ),
                  ariaLabel: t("groupBy.byGroup"),
                  tooltip: t("groupBy.byGroup"),
                  testId: "group-by-groups",
                },
                {
                  value: "host",
                  label: (
                    <>
                      <Server className="h-4 w-4" />
                      <span className="hidden sm:inline">{t("groupBy.byHost")}</span>
                    </>
                  ),
                  ariaLabel: t("groupBy.byHost"),
                  tooltip: t("hostBucketDescription"),
                  testId: "group-by-host",
                },
              ]}
            />
            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  variant={splitActive ? "default" : "outline"}
                  size="icon"
                  className="hidden lg:inline-flex"
                  onClick={() => setSplitView(!splitActive)}
                  aria-pressed={splitActive}
                  aria-label={t("splitView.toggle")}
                  data-testid="checks-split-view-toggle"
                >
                  <Columns2 className="h-4 w-4" />
                </Button>
              </TooltipTrigger>
              <TooltipContent>{t(splitActive ? "splitView.turnOff" : "splitView.turnOn")}</TooltipContent>
            </Tooltip>
            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  variant="outline"
                  size="icon"
                  onClick={handleRefresh}
                  disabled={isRefetching}
                  aria-label={t("common:refresh")}
                  data-testid="checks-refresh"
                >
                  <RefreshCw className={`h-4 w-4 ${isRefetching ? "animate-spin" : ""}`} />
                </Button>
              </TooltipTrigger>
              <TooltipContent>{t("common:refresh")}</TooltipContent>
            </Tooltip>
          </div>
        }
      />

      <CheckSplitView active={splitActive} org={org} checkUid={previewParam} onClose={() => setPreview(undefined)}>
      {groupBy === "groups" ? (
        groupsError ? (
          <QueryErrorView error={groupsError} org={org} onRetry={() => refetchGroups()} />
        ) : groupsLoading ? (
          <div className="space-y-2">
            {[...Array(6)].map((_, i) => (
              <Skeleton key={i} className="h-12 rounded-lg" />
            ))}
          </div>
        ) : groupFilterUnknown ? (
          <div
            className="space-y-3 rounded-xl border bg-card p-12 text-center shadow-card"
            data-testid="group-filter-unknown"
          >
            <p className="text-sm font-medium text-foreground">
              {t("groupFilterUnknown", { slug: groupParam })}
            </p>
            <Button variant="outline" onClick={() => setGroupFilter(undefined)} data-testid="group-filter-clear">
              {t("clearGroupFilter")}
            </Button>
          </div>
        ) : (
          <div className="space-y-4">
            {renderGroupSections("")}

            <UngroupedChecksSection
              org={org}
              checks={ungroupedChecks}
              isLoading={checksStreaming}
              error={checksError}
              onDeleteCheck={openDeleteDialog}
              onChangeGroup={setChangeGroupCheck}
              groups={groups || []}
              checksByUid={checksByUid}
            />

            {/* An organization with checks but no groups never meets the
                feature otherwise: the sections above render nothing, and the
                only trace of groups is a toolbar button (spec 2026-09-16-13).
                A one-line hint under the list, not a card above it: the
                checks themselves come first. No CTA here, the create action
                already lives once in the page header. */}
            {(groups?.length ?? 0) === 0 &&
              !isFiltering &&
              !checksStreaming &&
              ungroupedChecks.length > 0 && (
                <div
                  className="flex items-start gap-3 rounded-lg border border-dashed px-4 py-3"
                  data-testid="no-groups-empty-state"
                >
                  <FolderPlus className="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground" />
                  <div className="min-w-0 text-sm">
                    <p className="font-medium text-foreground">{t("noGroupsYet.title")}</p>
                    <p className="text-muted-foreground">{t("noGroupsYet.description")}</p>
                  </div>
                </div>
              )}

            {/* One page-level infinite-scroll sentinel for the whole list. */}
            <div ref={sentinelRef} className="flex justify-center py-4">
              {isFetchingNextPage && (
                <Loader2 className="h-5 w-5 animate-spin text-muted-foreground" />
              )}
            </div>

          </div>
        )
      ) : checksError && hostBuckets.length === 0 ? (
        <QueryErrorView
          error={checksError}
          org={org}
          onRetry={() => queryClient.invalidateQueries({ queryKey: ["checks", "infinite", org] })}
        />
      ) : checksLoading && hostBuckets.length === 0 ? (
        <div className="space-y-2">
          {[...Array(6)].map((_, i) => (
            <Skeleton key={i} className="h-12 rounded-lg" />
          ))}
        </div>
      ) : (
        <div className="space-y-4" data-testid="host-view">
          {hostBuckets.map(([hostKey, checks]) => (
            <HostSection
              key={hostKey ?? "no-host"}
              hostKey={hostKey}
              checks={checks}
              org={org}
              onDeleteCheck={openDeleteDialog}
              onChangeGroup={setChangeGroupCheck}
              groups={groups || []}
              checksByUid={checksByUid}
            />
          ))}

          {/* One page-level infinite-scroll sentinel for the whole list. */}
          <div ref={sentinelRef} className="flex justify-center py-4">
            {isFetchingNextPage && (
              <Loader2 className="h-5 w-5 animate-spin text-muted-foreground" />
            )}
          </div>

          {hostBuckets.length === 0 && !checksStreaming && !isFiltering && (
            <div className="space-y-3 rounded-xl border bg-card p-12 text-center shadow-card">
              <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-full bg-muted">
                <ListChecks className="h-6 w-6 text-muted-foreground" />
              </div>
              <p className="text-sm font-medium text-foreground" data-testid="checks-empty-title">
                {t("noChecksAtAll")}
              </p>
            </div>
          )}
        </div>
      )}
      </CheckSplitView>
      </div>
      </div>

      {/* Delete Check Dialog */}
      <AlertDialog
        open={!!deleteCheckUid}
        onOpenChange={(open) => {
          if (!open) setDeleteCheckUid(null);
        }}
      >
        <AlertDialogContent
          onCloseAutoFocus={(e) => {
            e.preventDefault();
            const uid = deleteDialogUidRef.current;
            deleteDialogUidRef.current = null;
            if (deleteConfirmedRef.current) {
              deleteConfirmedRef.current = false;
              focusPageHeading();
              return;
            }
            const trigger = uid ? rowMenuTriggerRegistry.get(uid) : null;
            if (trigger?.isConnected) trigger.focus();
            else focusPageHeading();
          }}
        >
          <AlertDialogHeader>
            <AlertDialogTitle>{t("dialog.deleteTitle")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("dialog.deleteDescription")}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{tc("cancel")}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                deleteConfirmedRef.current = true;
                void handleDeleteCheck();
              }}
              variant="destructive"
            >
              {tc("delete")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* New Group Dialog */}
      <Dialog
        open={showNewGroup}
        onOpenChange={(open) => {
          if (open) {
            setShowNewGroup(true);
          } else {
            closeNewGroupDialog();
          }
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("dialog.newGroupTitle")}</DialogTitle>
          </DialogHeader>
          <div className="space-y-4 py-2">
            <div className="space-y-2">
              <Label htmlFor="group-name">{tc("name")}</Label>
              <Input
                id="group-name"
                placeholder={t("dialog.groupNamePlaceholder")}
                value={newGroupName}
                onChange={(e) => {
                  setNewGroupName(e.target.value);
                }}
                onKeyDown={(e) => {
                  if (e.key === "Enter") handleCreateGroup();
                }}
                autoFocus
                data-testid="new-group-name-input"
              />
            </div>
            <div className="space-y-2">
              <Label htmlFor="group-slug">{t("dialog.groupSlug")}</Label>
              <Input
                id="group-slug"
                placeholder={newGroupSlugPreview.placeholder}
                value={newGroupSlug}
                onChange={(e) => {
                  setNewGroupSlug(e.target.value);
                  setNewGroupSlugError(undefined);
                }}
                onKeyDown={(e) => {
                  if (e.key === "Enter") handleCreateGroup();
                }}
                className={newGroupSlugError ? "border-destructive" : ""}
                aria-invalid={!!newGroupSlugError}
                data-testid="new-group-slug-input"
              />
              {newGroupSlugError ? (
                <p
                  className="text-xs text-destructive"
                  data-testid="new-group-slug-error"
                >
                  {newGroupSlugError}
                </p>
              ) : (
                <p
                  className="text-xs text-muted-foreground"
                  data-testid="new-group-slug-help"
                >
                  {newGroupSlugPreview.hint ?? t("dialog.groupSlugHelp")}
                </p>
              )}
            </div>
            <ParentGroupField
              org={org}
              value={newGroupParent}
              onChange={setNewGroupParent}
              id="new-group-parent"
              modal
            />
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={closeNewGroupDialog}>
              {tc("cancel")}
            </Button>
            <Button
              onClick={handleCreateGroup}
              disabled={!newGroupName.trim() || createGroup.isPending}
              data-testid="new-group-submit"
            >
              {createGroup.isPending ? (
                <Loader2 className="mr-2 h-4 w-4 animate-spin" />
              ) : null}
              {tc("create")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Import source dialog: pick where the checks come from, then preview. */}
      <Dialog open={importOpen} onOpenChange={(open) => (open ? setImportOpen(true) : closeImportDialog())}>
        <DialogContent className="max-w-lg">
          <DialogHeader>
            <DialogTitle>{t("dialog.importTitle")}</DialogTitle>
          </DialogHeader>
          <div className="space-y-4 py-2">
            <div className="space-y-2">
              <Label htmlFor="import-source">{t("dialog.importSource")}</Label>
              <Select
                value={importSource}
                onValueChange={(value) => {
                  setImportSource(value as ImportSourceId);
                  setImportText("");
                  setImportToken("");
                  setImportFileName("");
                }}
              >
                <SelectTrigger id="import-source" data-testid="import-source">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {IMPORT_SOURCES.map((source) => (
                    <SelectItem key={source} value={source} data-testid={`import-source-${source}`}>
                      {t(`dialog.importSources.${source}`)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <p className="text-xs text-muted-foreground">
                {t(`dialog.importSourceHelp.${importSource}`)}
              </p>
            </div>

            {TOKEN_AND_PAYLOAD_SOURCES.includes(importSource) && (
              <div className="space-y-2">
                <Label htmlFor="import-token" data-testid="import-token-label">
                  {t(importSource === "uptime-com" ? "dialog.importTokenUptimeCom" : "dialog.importTokenPingdom")}
                </Label>
                <PasswordInput
                  id="import-token"
                  data-testid="import-token"
                  value={importToken}
                  onChange={(e) => setImportToken(e.target.value)}
                  placeholder="••••••••"
                />
                <Alert data-testid="import-token-notice">
                  <AlertTitle>{t("dialog.importTokenNoticeTitle")}</AlertTitle>
                  <AlertDescription>{t("dialog.importTokenNotice")}</AlertDescription>
                </Alert>
              </div>
            )}

            {FILE_IMPORT_SOURCES.includes(importSource) || TOKEN_AND_PAYLOAD_SOURCES.includes(importSource) ? (
              <div className="space-y-2">
                <Label htmlFor="import-payload">{t("dialog.importPayload")}</Label>
                <Textarea
                  id="import-payload"
                  data-testid="import-payload"
                  // Monitoring exports carry credentials (spec 2026-11-17-08).
                  data-secret-input
                  rows={8}
                  className="font-mono text-xs"
                  value={importText}
                  onChange={(e) => {
                    setImportText(e.target.value);
                    setImportFileName("");
                  }}
                  placeholder={t(`dialog.importPlaceholder.${importSource}`)}
                />
                <div className="flex flex-wrap items-center gap-2">
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => fileInputRef.current?.click()}
                    data-testid="import-upload-button"
                  >
                    <Upload className="mr-2 h-4 w-4" />
                    {t("dialog.importUpload")}
                  </Button>
                  {importFileName && (
                    <span className="text-xs text-muted-foreground truncate">{importFileName}</span>
                  )}
                </div>
                <input
                  ref={fileInputRef}
                  type="file"
                  accept={IMPORT_ACCEPT[importSource]}
                  className="hidden"
                  onChange={handleImportFile}
                  data-testid="import-file-input"
                />
              </div>
            ) : (
              <div className="space-y-2">
                <Label htmlFor="import-token">{t("dialog.importToken")}</Label>
                <PasswordInput
                  id="import-token"
                  data-testid="import-token"
                  value={importToken}
                  onChange={(e) => setImportToken(e.target.value)}
                  placeholder="••••••••"
                />
                <Alert data-testid="import-token-notice">
                  <AlertTitle>{t("dialog.importTokenNoticeTitle")}</AlertTitle>
                  <AlertDescription>{t("dialog.importTokenNotice")}</AlertDescription>
                </Alert>
              </div>
            )}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={closeImportDialog}>
              {tc("cancel")}
            </Button>
            <Button
              onClick={handleImportPreview}
              data-testid="import-preview-button"
              disabled={
                importChecks.isPending ||
                convertChecks.isPending ||
                (TOKEN_AND_PAYLOAD_SOURCES.includes(importSource)
                  ? importText.trim() === "" && importToken.trim() === ""
                  : FILE_IMPORT_SOURCES.includes(importSource)
                    ? importText.trim() === ""
                    : importToken.trim() === "")
              }
            >
              {(importChecks.isPending || convertChecks.isPending) && (
                <Loader2 className="mr-2 h-4 w-4 animate-spin" />
              )}
              {t("dialog.importPreview")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Import Preview Dialog */}
      <Dialog open={!!importPreview} onOpenChange={() => setImportPreview(null)}>
        <DialogContent className="max-w-lg">
          <DialogHeader>
            <DialogTitle>{t("dialog.importPreview")}</DialogTitle>
          </DialogHeader>
          {importPreview && (
            <div className="space-y-4 py-2 max-h-[60vh] overflow-y-auto" data-testid="import-preview">
              <div className="grid grid-cols-3 gap-4 text-center">
                <div>
                  <div className="text-2xl font-bold text-green-600" data-testid="import-preview-created">
                    {importPreview.created}
                  </div>
                  <div className="text-sm text-muted-foreground">{t("dialog.toCreate")}</div>
                </div>
                <div>
                  <div className="text-2xl font-bold text-primary" data-testid="import-preview-updated">
                    {importPreview.updated}
                  </div>
                  <div className="text-sm text-muted-foreground">{t("dialog.toUpdate")}</div>
                </div>
                <div>
                  <div className="text-2xl font-bold text-red-600">{importPreview.errors.length}</div>
                  <div className="text-sm text-muted-foreground">{t("dialog.errors")}</div>
                </div>
              </div>
              {importPreview.errors.length > 0 && (
                <div className="rounded-md bg-red-50 dark:bg-red-950 p-3 text-sm">
                  {importPreview.errors.map((err) => (
                    <div key={err.index} className="text-red-700 dark:text-red-300">
                      <span className="font-mono">{err.slug}</span>: {err.error}
                    </div>
                  ))}
                </div>
              )}
              {importPreview.warnings.length > 0 && (
                <Alert variant="warning" data-testid="import-preview-warnings">
                  <AlertTitle>
                    {t("dialog.importWarnings", { count: importPreview.warnings.length })}
                  </AlertTitle>
                  <AlertDescription>
                    <ul className="list-disc space-y-1 pl-4">
                      {importPreview.warnings.map((warning, index) => (
                        <li key={`${warning.item ?? ""}-${warning.field ?? ""}-${index}`}>
                          {warning.item && <span className="font-medium">{warning.item}: </span>}
                          {warning.message}
                        </li>
                      ))}
                    </ul>
                  </AlertDescription>
                </Alert>
              )}
            </div>
          )}
          <DialogFooter>
            <Button variant="outline" onClick={() => setImportPreview(null)}>
              {tc("cancel")}
            </Button>
            <Button
              onClick={handleImportConfirm}
              data-testid="import-confirm-button"
              disabled={
                importChecks.isPending ||
                convertChecks.isPending ||
                (importPreview?.created === 0 && importPreview?.updated === 0)
              }
            >
              {(importChecks.isPending || convertChecks.isPending) && (
                <Loader2 className="mr-2 h-4 w-4 animate-spin" />
              )}
              {t("import")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Change Group Dialog */}
      <Dialog open={!!changeGroupCheck} onOpenChange={() => setChangeGroupCheck(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("dialog.changeGroupTitle")}</DialogTitle>
          </DialogHeader>
          <div className="space-y-4 py-2">
            <p className="text-sm text-muted-foreground">
              {t("dialog.moveCheckDescription", { name: changeGroupCheck?.name || changeGroupCheck?.slug })}
            </p>
            <div className="space-y-2">
              <Label>{t("dialog.group")}</Label>
              <Select
                value={changeGroupCheck?.checkGroupUid || "none"}
                onValueChange={async (value) => {
                  if (!changeGroupCheck) return;
                  const newGroupUid = value === "none" ? "" : value;
                  try {
                    await apiFetch(`/api/v1/orgs/${org}/checks/${changeGroupCheck.uid}`, {
                      method: "PATCH",
                      body: JSON.stringify({ checkGroupUid: newGroupUid }),
                    });
                    queryClient.invalidateQueries({ queryKey: ["checks", "infinite", org] });
                    queryClient.invalidateQueries({ queryKey: ["checkGroups", org] });
                    toast.success(t("toast.checkMoved"));
                    setChangeGroupCheck(null);
                  } catch (err) {
                    toast.error(err instanceof ApiError ? err.message : t("toast.moveFailed"));
                  }
                }}
              >
                <SelectTrigger data-testid="change-group-select">
                  <SelectValue placeholder={t("dialog.selectGroup")} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="none">{t("dialog.noGroup")}</SelectItem>
                  {(groups || []).map((g) => (
                    <SelectItem key={g.uid} value={g.uid}>
                      {g.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>
        </DialogContent>
      </Dialog>
      {/* Fixed, not in the flow: selecting never shifts the rows. */}
      {selectedList.length > 0 && (
        <div
          className="fixed inset-x-3 bottom-[calc(0.75rem+var(--safe-bottom))] z-40 flex flex-wrap items-center gap-2 rounded-lg border bg-card p-2 shadow-lg"
          style={barEdges ? { left: barEdges.left, width: barEdges.width } : undefined}
          data-testid="checks-bulk-bar"
        >
          <span className="px-2 text-sm font-medium" data-testid="checks-bulk-count">
            {t("bulkSelection.bulk.selected", { count: selectedList.length })}
          </span>
          <Button
            variant="destructive"
            size="sm"
            onClick={() => setBulkDeleteOpen(true)}
            data-testid="checks-bulk-delete-button"
          >
            <Trash2 className="mr-2 h-4 w-4" />
            {t("bulkSelection.bulk.delete")}
          </Button>
          {/* Only what would change something: both on a mixed selection. */}
          {selectedEnabled.length > 0 && (
            <Button
              variant="outline"
              size="sm"
              onClick={() => setBulkDisableOpen(true)}
              data-testid="checks-bulk-disable-button"
            >
              {t("detail.disable")}
            </Button>
          )}
          {selectedDisabled.length > 0 && (
            <Button
              variant="outline"
              size="sm"
              onClick={() => setBulkEnableOpen(true)}
              data-testid="checks-bulk-enable-button"
            >
              {t("detail.enable")}
            </Button>
          )}
          {/* Automatic placement is one way of setting the regions, so it
              sits under the same button. */}
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="outline" size="sm" data-testid="checks-bulk-set-regions-button">
                {t("setRegions.button")}
                <ChevronDown className="ml-1 h-4 w-4" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start">
              <DropdownMenuItem
                onSelect={() => setSetRegionsOpen(true)}
                data-testid="checks-bulk-choose-regions-item"
              >
                {t("bulkSelection.bulk.chooseRegions")}…
              </DropdownMenuItem>
              <DropdownMenuItem
                onSelect={() => setAutoPlacementOpen(true)}
                data-testid="checks-bulk-auto-placement-button"
              >
                {t("autoPlacement.button")}…
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
          <Button
            variant="outline"
            size="sm"
            onClick={() => setSetPeriodOpen(true)}
            data-testid="checks-bulk-set-period-button"
          >
            {t("bulkSelection.bulk.setPeriod")}…
          </Button>
          <Button
            variant="outline"
            size="sm"
            onClick={() => setMoveGroupOpen(true)}
            data-testid="checks-bulk-move-group-button"
          >
            {t("bulkSelection.bulk.moveToGroup")}…
          </Button>
          <Button
            variant="ghost"
            size="sm"
            onClick={() => setSelectedUids(new Set())}
            data-testid="checks-bulk-clear-button"
          >
            {t("bulkSelection.bulk.clear")}
          </Button>
        </div>
      )}
    </div>
    </ChecksPreviewContext.Provider>
    </ChecksSelectionContext.Provider>
  );
}

