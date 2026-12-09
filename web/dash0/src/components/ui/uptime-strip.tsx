import { useTranslation } from "react-i18next";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import {
  availabilityCellClass,
  availabilityDotClass,
  classifyAvailability,
  formatAvailabilityPct,
  type AvailabilityStatus,
} from "@/lib/availability-status";
import { cn } from "@/lib/utils";

export interface UptimeBucket {
  periodStart: string;
  availabilityPct?: number;
  durationMs?: number;
  /** Probe counts when the source row carried them. They exist only to feed the
   * shared small-bucket guard (a cell with a single failed sample is never
   * painted red); when they are absent the guard is skipped rather than assumed
   * satisfied. */
  totalChecks?: number;
  successfulChecks?: number;
  /** The server's classification, when the source carries one. It wins over the
   * local one so a `maintenance` cell (spec 2026-12-09-01) renders as such. */
  status?: AvailabilityStatus;
}

interface UptimeStripProps {
  buckets: UptimeBucket[];
  /** Width of one cell in seconds (default: one hour). Wider cells label their
   * tooltip with the date, not only the time of day. */
  bucketSeconds?: number;
  className?: string;
  /** Called when a cell is clicked. The click does not bubble, so a strip
   * inside a link opens the cell instead of following the link. */
  onCellClick?: (bucket: UptimeBucket) => void;
}

/** The tooltip label of a cell starting at `periodStart`: the time of day for
 * hourly cells, the date and time for sub-day cells, the date for daily ones. */
function uptimeCellLabel(periodStart: string, bucketSeconds = 3600): string {
  const date = new Date(periodStart);
  if (bucketSeconds >= 86400) {
    return date.toLocaleDateString([], { month: "short", day: "numeric" });
  }
  const time = date.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  if (bucketSeconds > 3600) {
    return `${date.toLocaleDateString([], { month: "short", day: "numeric" })} ${time}`;
  }
  return time;
}

/** Failures for the shared guard, or undefined when the bucket did not carry
 * counts — see UptimeBucket. */
function failuresOf(bucket: UptimeBucket): number | undefined {
  if (bucket.totalChecks === undefined || bucket.successfulChecks === undefined)
    return undefined;
  return Math.max(0, bucket.totalChecks - bucket.successfulChecks);
}

function UptimeCell({
  bucket,
  bucketSeconds,
  onCellClick,
}: {
  bucket: UptimeBucket;
  bucketSeconds?: number;
  onCellClick?: (bucket: UptimeBucket) => void;
}) {
  const { t } = useTranslation("common");
  const hourStr = uptimeCellLabel(bucket.periodStart, bucketSeconds);
  // The SHARED classification (mirrors the server's uptimebar.Classify), not a
  // local 100/0/else mapping — this strip used to carry its own green/amber/red
  // rule that disagreed with the status page.
  const status =
    bucket.status === "maintenance"
      ? "maintenance"
      : classifyAvailability(bucket.availabilityPct ?? null, failuresOf(bucket));
  const availLabel =
    formatAvailabilityPct(bucket.availabilityPct) ??
    (status === "maintenance" ? t("scheduledMaintenance") : t("noData"));

  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <div
          data-testid="uptime-cell"
          data-status={status}
          onClick={
            onCellClick
              ? (e) => {
                  e.preventDefault();
                  e.stopPropagation();
                  onCellClick(bucket);
                }
              : undefined
          }
          className={cn(
            // rounded-[2px], not rounded-sm: at this cell width the theme's
            // radius rounded the cells into pills and the strip stopped
            // reading as a continuous timeline.
            "h-6 flex-1 min-w-[2px] rounded-[2px] origin-center transition-transform duration-150 ease-out hover:scale-y-125 cursor-pointer",
            availabilityCellClass(status),
          )}
        />
      </TooltipTrigger>
      {/* No color override: the tooltip rides the shared popover surface so it
          themes with the app (the old hardcoded gray-900 slab stayed dark in
          light mode and washed out in dark mode). */}
      <TooltipContent>
        <div className="text-xs space-y-0.5">
          <p className="font-medium flex items-center gap-1.5 tabular-nums">
            <span
              className={cn(
                "inline-block h-2 w-2 rounded-full",
                availabilityDotClass(status),
              )}
            />
            {availLabel}
            {status === "maintenance" && bucket.availabilityPct !== undefined && (
              <span className="text-muted-foreground font-normal">
                {t("scheduledMaintenance")}
              </span>
            )}
          </p>
          <p className="text-muted-foreground tabular-nums">{hourStr}</p>
          {bucket.durationMs !== undefined && (
            <p className="text-muted-foreground tabular-nums">
              {Math.round(bucket.durationMs)}ms
            </p>
          )}
        </div>
      </TooltipContent>
    </Tooltip>
  );
}

/**
 * UptimeStrip renders one cell per provided bucket, oldest → newest.
 * Pure presentational component: pass already-grouped buckets in, no fetching.
 *
 * Cell colour comes from the shared `classifyAvailability` mapping in
 * `@/lib/availability-status` — the TypeScript twin of the server's
 * `uptimebar.Classify` — so this strip, the chart availability strip and the
 * public status page all paint the same numbers the same way. The badge SVG is
 * the deliberate exception (its own four-tier scale); see `uptimebar.Classify`.
 */
export function UptimeStrip({ buckets, bucketSeconds, className, onCellClick }: UptimeStripProps) {
  return (
    <div className={cn("flex items-center gap-0.5", className)}>
      {buckets.map((bucket, index) => (
        <UptimeCell
          key={bucket.periodStart || index}
          bucket={bucket}
          bucketSeconds={bucketSeconds}
          onCellClick={onCellClick}
        />
      ))}
    </div>
  );
}
