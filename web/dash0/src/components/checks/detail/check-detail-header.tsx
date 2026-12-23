import { useRef, useState } from "react";
import { Link, useNavigate, useRouter } from "@tanstack/react-router";
import { Trans, useTranslation } from "react-i18next";
import {
  AlertTriangle,
  BadgeCheck,
  BookOpen,
  Check as CheckIcon,
  Clock,
  Copy,
  Ellipsis,
  Eraser,
  ExternalLink,
  Globe,
  Hash,
  History,
  Link2,
  Loader2,
  MapPin,
  LayoutTemplate,
  Network,
  Pencil,
  Power,
  Terminal,
  Timer,
  Trash2,
  X,
} from "lucide-react";
import { toast } from "sonner";
import { ApiError } from "@/api/client";
import { GoneFromSourceAlert } from "@/components/checks/detail/check-discovery-cards";
import {
  useCheckDependencies,
  useCloneCheck,
  useDeleteCheck,
  useIncidents,
  useUpdateCheck,
  type Check,
} from "@/api/hooks";
import type { ScopeError } from "@/contexts/LiveEventsContext";
import { useAuth } from "@/contexts/AuthContext";
import { useIsDemoSession } from "@/hooks/use-is-demo-session";
import { buildCurlCommand, curlCommandHasPlaceholders } from "@/lib/curl-command";
import { checkTargetOf } from "@/lib/check-target";
import { lastRealResultAt } from "@/lib/check-freshness";
import { parsePeriodMs } from "@/lib/check-detail-format";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { TimeAgo } from "@/components/ui/time-ago";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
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
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { StatusBadge } from "@/components/shared/status-badge";
import {
  CouldNotRunBadge,
  SampleBadge,
  SampleCheckAlert,
  isPausedSample,
  DisabledBadge,
  InvertedBadge,
} from "@/components/checks/sample";
import {
  CheckTypeBadge,
  CheckTypeTile,
  translatedCheckTypeLabel,
} from "@/components/shared/check-type-identity";
import { formatDurationCoarse } from "@/components/shared/relative-time";
import { docsHrefForType } from "@/components/shared/check-type-docs-anchors";
import { SloCoverageChip } from "@/components/slos/slo-coverage-chip";
import { ResetHistoryDialog } from "@/components/checks/reset-history-dialog";
import { PublishOnStatusPageDialog } from "@/components/checks/publish-on-status-page-dialog";
import { RunNowButton } from "@/components/checks/run-now-button";
import { TemplateBadge } from "@/components/checks/templates";

/**
 * The check detail page's header: name, status and type badges, the meta line
 * (target, interval, regions, last run, slug) and the actions (run now,
 * enable/disable, edit, the more-actions menu and the dialogs they open).
 */
export function CheckDetailHeader({
  org,
  checkUid,
  check,
  isPendingFirstRun,
  checkLiveError,
  publishOpen,
  onPublishOpenChange,
}: {
  org: string;
  /** The route parameter: a uid or a slug. */
  checkUid: string;
  check: Check;
  isPendingFirstRun: boolean;
  checkLiveError: ScopeError | undefined;
  /** The "Publish on a status page" dialog, also opened from outside the header. */
  publishOpen: boolean;
  onPublishOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation(["checks", "common", "nav", "dependencies"]);
  // Same query as the Dependencies card below, so it costs no extra request.
  const { data: deps } = useCheckDependencies(org, checkUid);
  const hasDependencies =
    (deps?.dependsOn?.length ?? 0) > 0 || (deps?.dependedOnBy?.length ?? 0) > 0;
  const navigate = useNavigate();
  const router = useRouter();
  const { user: authUser } = useAuth();
  const isDemoSession = useIsDemoSession();
  const [disableDialogOpen, setDisableDialogOpen] = useState(false);
  const [resolveOnDisable, setResolveOnDisable] = useState(true);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [resetHistoryOpen, setResetHistoryOpen] = useState(false);
  const [editingSlug, setEditingSlug] = useState(false);
  const [slugValue, setSlugValue] = useState("");
  const slugInputRef = useRef<HTMLInputElement>(null);
  // The ⋮ menu lives in the header; dialogs opened from its items (and from
  // the sample/gone alerts) return focus to the element that opened them —
  // the menu item itself unmounts, so fall back to the ⋮ trigger.
  const actionsTriggerRef = useRef<HTMLButtonElement>(null);
  const deleteOpenerRef = useRef<HTMLElement | null>(null);
  const openDeleteDialog = () => {
    deleteOpenerRef.current =
      document.activeElement instanceof HTMLElement ? document.activeElement : null;
    setDeleteOpen(true);
  };
  const setPublishOpen = onPublishOpenChange;

  // Absent on old servers and on caller-independent answers: editable.
  const editable = check.canEdit !== false;
  // A template never runs (spec 2026-12-17-30): no run now, no enable, no
  // badges, no status page.
  const isTemplate = !!check.template;

  const deleteCheck = useDeleteCheck(org);
  const cloneCheck = useCloneCheck(org);
  const updateCheck = useUpdateCheck(org, checkUid);

  const startEditingSlug = () => {
    setSlugValue(check.slug || "");
    setEditingSlug(true);
    setTimeout(() => {
      slugInputRef.current?.focus();
      slugInputRef.current?.select();
    }, 0);
  };

  const saveSlug = async () => {
    const trimmed = slugValue.trim();
    if (trimmed === (check.slug || "")) {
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
    setSlugValue(check.slug || "");
  };

  const handleDelete = async () => {
    try {
      await deleteCheck.mutateAsync(checkUid);
      toast.success(t("checks:toast.deleted"));
      navigate({ to: "/orgs/$org/checks", params: { org } });
    } catch (err) {
      // A refused delete (409) says why: the check is a tunnel or a broker
      // check that others use, and the server names them.
      toast.error(t("checks:detail.toast.deleteFailed"), {
        description:
          err instanceof ApiError && err.status === 409
            ? err.message
            : undefined,
      });
    }
  };

  // "Try again" on a paused sample: enabling it sets it back to pending
  // server-side, for a full new grace period (spec 2026-12-16-22).
  const handleTryAgain = async () => {
    try {
      await updateCheck.mutateAsync({ enabled: true });
      toast.success(t("checks:samples.tryAgainToast"));
    } catch {
      toast.error(t("checks:samples.tryAgainFailed"));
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
      checkUid: check.uid,
      state: "active",
      size: 100,
      enabled: !!check.uid,
    });
  const openIncidentCount = activeIncidents?.data?.length ?? 0;
  // Until the open-incident count is known, a click on "Disable" cannot tell
  // whether to ask about resolving them: it would disable the check straight
  // away and leave its incidents open. Hold the button until it is known (a
  // failed fetch ends the loading state, and the plain disable is used).
  const disableAwaitsIncidents = !!check.enabled && activeIncidentsLoading;

  // Disabling a check with open incidents asks whether to close them too:
  // a disabled check has no jobs, so nothing else ever would.
  const handleDisableClick = () => {
    if (check.enabled && openIncidentCount > 0) {
      setResolveOnDisable(true);
      setDisableDialogOpen(true);
      return;
    }
    handleToggleEnabled();
  };

  const handleToggleEnabled = async (resolveOpenIncidents?: boolean) => {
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

  const headerStatus = check.status ?? check.lastResult?.status;
  const checkDisplayName =
    check.name || check.slug || check.uid?.slice(0, 8) || "";
  const headerTarget = checkTargetOf(check.config);
  const headerTargetIsUrl = headerTarget
    ? /^https?:\/\//i.test(headerTarget)
    : false;
  const headerPeriodMs = parsePeriodMs(check.period);
  const headerLastResultAt = lastRealResultAt(check);

  return (
    <div className="flex flex-col gap-3" data-testid="check-detail-header">
      <SampleCheckAlert
        check={check}
        canEdit={editable}
        busy={updateCheck.isPending}
        onTryAgain={handleTryAgain}
        onDelete={openDeleteDialog}
      />
      <GoneFromSourceAlert
        org={org}
        check={check}
        canEdit={editable}
        busy={updateCheck.isPending || disableAwaitsIncidents}
        onPause={handleDisableClick}
        onDelete={openDeleteDialog}
      />
      <div className="flex flex-wrap items-start gap-3">
        {/* basis-76: the tile, its gap and a 64-unit text column, the width
            under which the actions wrap below the title. */}
        <div className="flex min-w-0 flex-1 basis-76 items-start gap-3">
          <CheckTypeTile type={check.type} />
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
              <h1
                className="text-xl font-semibold tracking-tight sm:text-2xl min-w-0 max-w-full truncate"
                data-testid="check-detail-title"
              >
                {checkDisplayName}
              </h1>
              {isTemplate ? (
                <TemplateBadge className="shrink-0" />
              ) : isPausedSample(check) ? (
                <CouldNotRunBadge />
              ) : check.enabled === false ? (
  <DisabledBadge lastStatus={headerStatus} />
              ) : (
                <StatusBadge status={headerStatus} className="shrink-0" />
              )}
              <CheckTypeBadge type={check.type} className="shrink-0" />
              {check.inverted && <InvertedBadge />}
              {check.sample && <SampleBadge />}
              {check.uid && <SloCoverageChip org={org} checkUid={check.uid} />}
              {isPendingFirstRun && !isTemplate && (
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
                      data-testid="check-meta-target-link"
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
                    data-testid="check-slug-link"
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
                    aria-label={t("editSlug")}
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
                    data-testid="check-slug-cancel-button"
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
                    data-testid="check-uid-link"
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
        </div>
        <div className="flex shrink-0 items-center gap-2">
          {check.enabled && !isTemplate && <RunNowButton org={org} checkUid={checkUid} />}
          {editable && !isTemplate && (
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
              data-testid="check-edit-button"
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
                ref={actionsTriggerRef}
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
              {!isTemplate && (
                <DropdownMenuItem asChild>
                  <Link
                    to="/orgs/$org/checks/$checkUid/save-as-template"
                    params={{ org, checkUid }}
                    data-testid="check-save-as-template-menu-item"
                  >
                    <LayoutTemplate className="mr-2 h-4 w-4" />
                    {t("checks:templates.saveAs")}
                  </Link>
                </DropdownMenuItem>
              )}
              {!isTemplate && (<>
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
                  data-testid="check-badges-link"
                  to="/orgs/$org/checks/$checkUid/badges"
                  params={{ org, checkUid }}
                  search={{}}
                >
                  <BadgeCheck className="mr-2 h-4 w-4" />
                  {t("checks:detail.badges")}
                </Link>
              </DropdownMenuItem>
              </>)}
              {hasDependencies && (
                <DropdownMenuItem asChild>
                  <Link
                    to="/orgs/$org/dependency-tree"
                    params={{ org }}
                    search={{ focus: checkUid }}
                    title={t("dependencies:viewInTree")}
                    data-testid="check-dependency-tree-link"
                  >
                    <Network className="mr-2 h-4 w-4" />
                    {t("nav:dependencyTree")}
                  </Link>
                </DropdownMenuItem>
              )}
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
                onSelect={openDeleteDialog}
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
            onCloseAutoFocus={(e) => {
              e.preventDefault();
              if (actionsTriggerRef.current?.isConnected) {
                actionsTriggerRef.current.focus();
              }
            }}
          />

          {/* Triggerless, controlled delete dialog */}
          <AlertDialog open={deleteOpen} onOpenChange={setDeleteOpen}>
            <AlertDialogContent
              data-testid="delete-check-dialog"
              onCloseAutoFocus={(e) => {
                e.preventDefault();
                const opener = deleteOpenerRef.current;
                deleteOpenerRef.current = null;
                if (opener?.isConnected) opener.focus();
                else if (actionsTriggerRef.current?.isConnected) {
                  actionsTriggerRef.current.focus();
                }
              }}
            >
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
                  data-testid="delete-check-confirm"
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
  );
}
