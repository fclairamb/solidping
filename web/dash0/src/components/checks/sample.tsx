import { useTranslation } from "react-i18next";
import { FlaskConical, Info, Loader2, RotateCcw, Trash2 } from "lucide-react";

import type { Check } from "@/api/hooks";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { StatusBadge } from "@/components/shared/status-badge";
import { statusStyle } from "@/lib/status-style";
import type { TranslateFn } from "@/lib/i18n-types";
import { cn } from "@/lib/utils";

// First-boot sample checks in the dashboard (spec 2026-12-16-22). A sample is
// a check the server seeded so a fresh install is not empty; one that never
// worked from this server is paused (`sampleState: "unavailable"`) instead of
// opening an incident. Nothing here is red: a paused sample is not an outage.

type SampleFields = Pick<Check, "sample" | "sampleState">;

/** A sample the server paused because it never worked from here. */
export function isPausedSample(check: SampleFields | undefined | null): boolean {
  return !!check?.sample && check.sampleState === "unavailable";
}

const FAILED_STATUSES = new Set(["down", "error", "timeout"]);

/** A sample still in its grace period whose last run failed. */
export function isFailingPendingSample(check: Check | undefined | null): boolean {
  return (
    !!check?.sample &&
    check.sampleState === "pending" &&
    FAILED_STATUSES.has(check.lastResult?.status ?? "")
  );
}

/** The error text of a check's last result, "" when it has none. */
export function lastResultError(check: Check | undefined | null): string {
  const error = check?.lastResult?.output?.error;
  return typeof error === "string" ? error : "";
}

/**
 * How many samples the org has: the `samples` stat until the sample list has
 * loaded, then the list's length. The stats are cached server-side for about a
 * minute, so after "Keep them" or a delete only the list is current.
 */
export function liveSampleCount(statCount: number, samples: Check[] | undefined): number {
  return samples ? samples.length : statCount;
}

/** The "Sample" label, with what a sample is in its tooltip. */
export function SampleBadge({ className }: { className?: string }) {
  const { t } = useTranslation("checks");
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Badge variant="secondary" className={cn("shrink-0 text-xs", className)} data-testid="sample-badge">
          {t("samples.badge")}
        </Badge>
      </TooltipTrigger>
      <TooltipContent data-testid="sample-badge-tooltip">{t("samples.badgeTooltip")}</TooltipContent>
    </Tooltip>
  );
}

/** The neutral "Could not run here" badge of a paused sample. */
export function CouldNotRunBadge({ className }: { className?: string }) {
  const { t } = useTranslation("checks");
  return (
    <Badge
      variant="outline"
      className={cn("shrink-0 whitespace-nowrap text-muted-foreground", className)}
      data-testid="sample-could-not-run"
    >
      {t("samples.couldNotRun")}
    </Badge>
  );
}

/**
 * The neutral "Disabled" badge of a check the user turned off. A disabled check
 * keeps the status of its last run, which is not its state now: the title
 * names that last status instead.
 */
export function DisabledBadge({ lastStatus, className }: { lastStatus?: string | null; className?: string }) {
  const { t } = useTranslation("checks");
  const title = lastStatus
    ? t("disabledLastStatus", { status: t(statusStyle(lastStatus).labelKey, statusStyle(lastStatus).defaultLabel) })
    : undefined;
  return (
    <Badge
      variant="secondary"
      className={cn("shrink-0 whitespace-nowrap", className)}
      data-testid="check-disabled-badge"
      data-last-status={lastStatus ?? undefined}
      title={title}
    >
      {t("status.disabled")}
    </Badge>
  );
}

/**
 * The outline "Inverted" badge of a check whose result meaning is flipped: a
 * succeeding probe reports down, a failing one up. Without it, a green
 * "Up" status would read as the target being on.
 */
export function InvertedBadge({ className }: { className?: string }) {
  const { t } = useTranslation("checks");
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Badge
          variant="outline"
          className={cn("shrink-0 whitespace-nowrap text-muted-foreground", className)}
          data-testid="check-inverted-badge"
        >
          {t("status.inverted")}
        </Badge>
      </TooltipTrigger>
      <TooltipContent data-testid="check-inverted-badge-tooltip">
        {t("status.invertedTitle")}
      </TooltipContent>
    </Tooltip>
  );
}

/**
 * A check's status badge: "Could not run here" for a paused sample and
 * "Disabled" for a disabled check, whatever its last status, the usual
 * StatusBadge otherwise. StatusBadge itself keeps taking a wire status.
 */
export function CheckStatusBadge({
  check,
  status,
  className,
}: {
  check: Check;
  /** Overrides the status read from the check (live status, then last result). */
  status?: string | null;
  className?: string;
}) {
  if (isPausedSample(check)) return <CouldNotRunBadge className={className} />;
  const shown = status ?? check.status ?? check.lastResult?.status;
  if (check.enabled === false) return <DisabledBadge lastStatus={shown} className={className} />;
  return <StatusBadge status={shown} className={className} />;
}

/** The title of a check's status dot: "Could not run here", "Disabled" or none. */
export function checkDotTitle(
  check: Check,
  t: TranslateFn,
): string | undefined {
  if (isPausedSample(check)) return t("checks:samples.couldNotRun");
  return check.enabled === false ? t("checks:detail.disabled") : undefined;
}

/**
 * The notice above the checks list while the org has samples: what they are,
 * how many were paused, a link to show only them, and (to a caller who may
 * delete checks) "Remove the samples" and "Keep them". Presentational: the
 * page owns the data and the actions.
 */
export function SamplesNotice({
  count,
  paused,
  filterActive,
  canManage,
  busy = false,
  onToggleFilter,
  onRemove,
  onKeep,
}: {
  count: number;
  paused: number;
  /** True while the list shows only the samples. */
  filterActive: boolean;
  canManage: boolean;
  busy?: boolean;
  onToggleFilter: () => void;
  onRemove: () => void;
  onKeep: () => void;
}) {
  const { t } = useTranslation("checks");
  if (count <= 0) return null;

  return (
    <Alert data-testid="samples-notice">
      <FlaskConical />
      <AlertDescription className="space-y-2">
        <p>
          <span data-testid="samples-notice-text">{t("samples.notice.intro", { count })}</span>
          {paused > 0 && (
            <span data-testid="samples-notice-paused"> {t("samples.notice.paused", { count: paused })}</span>
          )}
        </p>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="link"
            size="sm"
            className="h-auto px-0"
            onClick={onToggleFilter}
            data-testid="samples-notice-filter"
          >
            {filterActive ? t("samples.notice.showAll") : t("samples.notice.show")}
          </Button>
          {canManage && (
            <>
              <Button
                variant="outline"
                size="sm"
                onClick={onRemove}
                disabled={busy}
                data-testid="samples-notice-remove"
              >
                <Trash2 className="mr-2 h-4 w-4" />
                {t("samples.notice.remove")}
              </Button>
              <Button
                variant="outline"
                size="sm"
                onClick={onKeep}
                disabled={busy}
                data-testid="samples-notice-keep"
              >
                {busy && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
                {t("samples.notice.keep")}
              </Button>
            </>
          )}
        </div>
      </AlertDescription>
    </Alert>
  );
}

/** Docs section on ICMP, linked from a paused icmp sample. */
export const ICMP_DOCS_URL = "https://docs.solidping.io/features/check-types#icmp";

/**
 * The alert on a sample's page: a failing pending sample is told it will be
 * paused, a paused one reads "Could not run here" with its last error, "Try
 * again" and "Delete". An ok sample, or an ordinary check, gets none.
 */
export function SampleCheckAlert({
  check,
  canEdit,
  busy = false,
  onTryAgain,
  onDelete,
}: {
  check: Check;
  canEdit: boolean;
  busy?: boolean;
  onTryAgain: () => void;
  onDelete: () => void;
}) {
  const { t } = useTranslation("checks");

  if (isFailingPendingSample(check)) {
    return (
      <Alert data-testid="sample-pending-alert">
        <Info />
        <AlertDescription>{t("samples.alert.pending")}</AlertDescription>
      </Alert>
    );
  }

  if (!isPausedSample(check)) return null;

  const error = lastResultError(check);
  return (
    <Alert data-testid="sample-unavailable-alert">
      <Info />
      <AlertTitle>{t("samples.couldNotRun")}</AlertTitle>
      <AlertDescription className="space-y-2">
        <p>{t("samples.alert.unavailable")}</p>
        {error && (
          <div>
            <span className="font-medium">{t("samples.alert.lastError")}</span>{" "}
            <code
              className="whitespace-pre-wrap break-words font-mono text-xs"
              data-testid="sample-last-error"
            >
              {error}
            </code>
          </div>
        )}
        {check.type === "icmp" && (
          <a
            href={ICMP_DOCS_URL}
            target="_blank"
            rel="noreferrer"
            className="text-primary hover:underline"
            data-testid="sample-icmp-docs"
          >
            {t("samples.alert.icmpDocs")}
          </a>
        )}
        {canEdit && (
          <div className="flex flex-wrap gap-2 pt-1">
            <Button size="sm" variant="outline" onClick={onTryAgain} disabled={busy} data-testid="sample-try-again">
              <RotateCcw className="mr-2 h-4 w-4" />
              {t("samples.tryAgain")}
            </Button>
            <Button size="sm" variant="outline" onClick={onDelete} data-testid="sample-delete">
              <Trash2 className="mr-2 h-4 w-4" />
              {t("samples.alert.delete")}
            </Button>
          </div>
        )}
      </AlertDescription>
    </Alert>
  );
}
