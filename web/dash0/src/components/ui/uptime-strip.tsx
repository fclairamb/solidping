import { useId, useState } from "react";
import { useTranslation } from "react-i18next";
import type { TFunction } from "i18next";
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
  /** Activates the composite-slider behaviour: the strip itself becomes the
   * single focusable widget (role="slider") and handles keyboard + pointer
   * input for the whole timeline. Cells stay presentational. */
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

/** Shared by each cell's accessible name and the composite slider's
 * aria-valuetext, so a keyboard/SR user hears exactly what the tooltip shows. */
function describeBucket(
  t: TFunction,
  bucket: UptimeBucket,
  bucketSeconds?: number,
) {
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
  const cellAriaLabel = t("uptimeCellAria", {
    time: hourStr,
    value:
      bucket.durationMs !== undefined
        ? `${availLabel}, ${Math.round(bucket.durationMs)}ms`
        : availLabel,
  });
  return { hourStr, status, availLabel, cellAriaLabel };
}

function UptimeCell({
  bucket,
  bucketSeconds,
  index,
  active,
}: {
  bucket: UptimeBucket;
  bucketSeconds?: number;
  index: number;
  active?: boolean;
}) {
  const { t } = useTranslation("common");
  const { hourStr, status, availLabel, cellAriaLabel } = describeBucket(
    t,
    bucket,
    bucketSeconds,
  );
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        {/* Cells are NEVER interactive: role="img" with a name, no tabindex,
            no click handler of their own. Pointer events bubble to the strip,
            which is the single hit target for the composite slider (keeps axe
            target-size happy — cells are only a few px wide). */}
        <div
          role="img"
          aria-label={cellAriaLabel}
          data-testid="uptime-cell"
          data-status={status}
          data-bucket-index={index}
          data-active={active ? "true" : undefined}
          className={cn(
            // rounded-[2px], not rounded-sm: at this cell width the theme's
            // radius rounded the cells into pills and the strip stopped
            // reading as a continuous timeline.
            "h-6 flex-1 min-w-[2px] rounded-[2px] origin-center",
            "transition-transform duration-150 ease-out motion-safe:hover:scale-y-125",
            // Active-cell indication only while the strip (the `.group`
            // slider container) has keyboard focus, so the default unfocused
            // screenshot is unchanged. Ring is painted on the box-shadow
            // layer, so it never shifts the layout.
            active &&
              "group-focus-visible:ring-2 group-focus-visible:ring-ring group-focus-visible:ring-offset-1",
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
 *
 * Accessibility model (composite "slider"): individual cells are only a
 * few pixels wide, so one tab stop + hit target per cell blew up axe's
 * target-size rule and flooded the tab order. Instead:
 *
 * - With `onCellClick`, the whole strip is ONE focusable widget
 *   (`role="slider"`, horizontal). Arrow keys move the selected bucket,
 *   Home/End jump to the ends, Enter/Space activate the selection. Cells are
 *   non-focusable `role="img"` elements with names; the screen-reader user
 *   gets the selected hour via `aria-valuetext`.
 * - Pointer clicks are delegated: the handler resolves the bucket from the
 *   `data-bucket-index` attribute of whatever was hit, falling back to a
 *   proportional mapping of the click's x position for gaps/padding. The
 *   container is the only pointer target (≥24px tall, full width), so axe's
 *   target-size passes.
 * - A visually hidden instruction span sits SIBLING to the slider (slider
 *   descendants are presentational) and is referenced via aria-describedby.
 * - Without `onCellClick`, the strip is a plain div and cells stay inert
 *   named images — never an unnamed clickable-looking div.
 */
export function UptimeStrip({
  buckets,
  bucketSeconds,
  className,
  onCellClick,
}: UptimeStripProps) {
  const { t } = useTranslation("common");
  const instructionsId = useId();
  const [activeIndex, setActiveIndex] = useState(0);
  const lastIndex = Math.max(0, buckets.length - 1);
  // Clamp against bucket-list changes (refetch, window shift) so valuenow
  // never points past the end.
  const safeActive = Math.min(Math.max(0, activeIndex), lastIndex);
  const labelFor = (index: number) => {
    const bucket = buckets[index];
    return bucket ? describeBucket(t, bucket, bucketSeconds).cellAriaLabel : "";
  };

  const handleKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
    if (buckets.length === 0) return;
    switch (e.key) {
      case "ArrowRight":
      case "ArrowDown":
        e.preventDefault();
        setActiveIndex(Math.min(safeActive + 1, buckets.length - 1));
        return;
      case "ArrowLeft":
      case "ArrowUp":
        e.preventDefault();
        setActiveIndex(Math.max(safeActive - 1, 0));
        return;
      case "Home":
        e.preventDefault();
        setActiveIndex(0);
        return;
      case "End":
        e.preventDefault();
        setActiveIndex(buckets.length - 1);
        return;
      case "Enter":
      case " ":
        e.preventDefault();
        activate(buckets[safeActive]);
        return;
      default:
        return;
    }
  };

  const handleClick = (e: React.MouseEvent<HTMLDivElement>) => {
    if (buckets.length === 0) return;
    // Glance rows place the strip OUTSIDE their stretched name link (above it
    // via `relative z-10`), so a click here never reaches the row link; this
    // guard stays as harmless belt-and-braces for any future caller embedding
    // a strip inside a link.
    e.preventDefault();
    e.stopPropagation();
    const hit = (e.target as HTMLElement).closest("[data-bucket-index]");
    let index: number;
    if (hit) {
      index = Number(hit.getAttribute("data-bucket-index"));
    } else {
      // Click landed on a gap / padding / the container itself: map the x
      // position proportionally onto the bucket range.
      const rect = e.currentTarget.getBoundingClientRect();
      index =
        rect.width > 0
          ? Math.floor(((e.clientX - rect.left) / rect.width) * buckets.length)
          : 0;
    }
    index = Math.min(Math.max(0, index), buckets.length - 1);
    setActiveIndex(index);
    activate(buckets[index]);
  };

  if (!onCellClick) {
    return (
      <div className={cn("flex items-center gap-0.5", className)}>
        {buckets.map((bucket, index) => (
          <UptimeCell
            key={bucket.periodStart || index}
            bucket={bucket}
            bucketSeconds={bucketSeconds}
            index={index}
          />
        ))}
      </div>
    );
  }

  // Narrowed past the guard above; the callbacks below call it directly.
  const activate = onCellClick;

  return (
    <>
      <div
        role="slider"
        tabIndex={0}
        aria-label={t("uptimeStripAria")}
        aria-valuemin={0}
        aria-valuemax={lastIndex}
        aria-valuenow={safeActive}
        aria-valuetext={labelFor(safeActive)}
        aria-orientation="horizontal"
        aria-describedby={instructionsId}
        onKeyDown={handleKeyDown}
        onClick={handleClick}
        data-testid="uptime-strip"
        className={cn(
          "group flex items-center gap-0.5 cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
          className,
        )}
      >
        {buckets.map((bucket, index) => (
          <UptimeCell
            key={bucket.periodStart || index}
            bucket={bucket}
            bucketSeconds={bucketSeconds}
            index={index}
            active={index === safeActive}
          />
        ))}
      </div>
      {/* Sibling, not child: slider descendants are presentational, so the
          instructions must live outside the role="slider" element. */}
      <span id={instructionsId} className="sr-only">
        {t("uptimeStripInstructions")}
      </span>
    </>
  );
}
