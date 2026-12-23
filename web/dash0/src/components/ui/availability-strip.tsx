import { useTranslation } from "react-i18next";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import {
  availabilityCellClass,
  availabilityDotClass,
  formatAvailabilityPct,
  type AvailabilityStatus,
} from "@/lib/availability-status";
import { bucketCoveragePct, LOW_BUCKET_COVERAGE } from "@/lib/check-freshness";
import { cn } from "@/lib/utils";

/** One cell of the strip. Shaped like the API's AvailabilityBucket so a response
 * row can be passed straight through. `availabilityPct` null (with
 * `hasData: false`) is the no-data state — gray, never green. */
export interface AvailabilityStripCell {
  periodStart: string;
  periodEnd: string;
  hasData: boolean;
  availabilityPct: number | null;
  totalChecks: number;
  successfulChecks: number;
  status: AvailabilityStatus;
}

interface AvailabilityStripProps {
  cells: AvailabilityStripCell[];
  /** Rendered inside the tooltip above the timestamps. */
  className?: string;
  /** Prefix for the per-cell `data-testid`, so more than one strip can live on
   * a page (the design reference renders several). */
  testIdPrefix?: string;
  /** Cell height. The chart strip is deliberately shorter than the dashboard's
   * 24h strip so it reads as an axis annotation, not a second chart. */
  height?: "sm" | "md";
  /**
   * max(1, regions) / period — results the check should produce per second.
   * When set, a cell whose probes fall short of it says "measured 67% of the
   * interval" in its tooltip (spec 2026-09-25-02): a green cell over a gap is
   * green only for the part that was measured.
   */
  probesPerSecond?: number;
  /** The check's creation time: nothing is expected before it. */
  measuredFrom?: string;
  /** Makes every cell a button calling this. Without it the cells are inert
   * images with a tooltip, and must not look clickable. */
  onCellClick?: (cell: AvailabilityStripCell) => void;
}

/** Compact "Mon 14:00 → 20:00" style span label, adapted to the bucket width. */
function formatSpan(startIso: string, endIso: string): string {
  const start = new Date(startIso);
  const end = new Date(endIso);
  const spanMs = end.getTime() - start.getTime();
  const dayOpts: Intl.DateTimeFormatOptions = {
    month: "short",
    day: "numeric",
  };
  const timeOpts: Intl.DateTimeFormatOptions = {
    hour: "2-digit",
    minute: "2-digit",
  };

  // A whole-day bucket has no useful clock component — showing "00:00 → 00:00"
  // is noise, and the reader wants the date.
  if (spanMs >= 24 * 3_600_000)
    return start.toLocaleDateString([], { ...dayOpts, year: undefined });

  return `${start.toLocaleDateString([], dayOpts)} ${start.toLocaleTimeString(
    [],
    timeOpts,
  )} → ${end.toLocaleTimeString([], timeOpts)}`;
}

function StripCell({
  cell,
  testId,
  height,
  coveragePct,
  onClick,
}: {
  cell: AvailabilityStripCell;
  testId?: string;
  height: "sm" | "md";
  coveragePct: number | null;
  onClick?: (cell: AvailabilityStripCell) => void;
}) {
  const { t } = useTranslation("checks");
  const pctLabel = formatAvailabilityPct(cell.availabilityPct);
  const statusLabel = t(`detail.availabilityStrip.status.${cell.status}`);
  const headline = pctLabel ?? t("detail.availabilityStrip.noData");
  const cellProps = {
    "aria-label": `${formatSpan(cell.periodStart, cell.periodEnd)}: ${headline}`,
    "data-status": cell.status,
    className: cn(
      // rounded-[2px], not rounded-sm: at this cell width the theme radius
      // rounds the cells into pills and the strip stops reading as a
      // continuous timeline.
      "flex-1 min-w-[2px] rounded-[2px] origin-center",
      "transition-transform duration-150 ease-out hover:scale-y-125",
      onClick &&
        "cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
      height === "sm" ? "h-3" : "h-6",
      availabilityCellClass(cell.status),
    ),
  };

  return (
    <Tooltip
      // Cells are a few pixels wide and packed edge to edge; the shared
      // TooltipProvider's hoverable-content "grace area" tracks a
      // POINTER-IN-TRANSIT flag at the PROVIDER level, not per Tooltip root.
      // The flag is set the instant the pointer leaves an open cell's trigger
      // heading toward its much wider floating content, and while it is set
      // every OTHER trigger's onPointerMove is a no-op (Radix source:
      // TooltipTrigger gates onPointerMove on
      // `!providerContext.isPointerInTransitRef.current`). Sliding along the
      // strip then leaves the neighbouring cell's tooltip never asked to open
      // while the previous one stays up — the popup keeps showing the period
      // you just left. These tooltips are read-only labels; nothing in them
      // needs the pointer to travel into the content, so dropping the grace
      // area makes every cell open and close independently. Same fix as
      // status0's availability bar (components/shared/availability-bar.tsx).
      disableHoverableContent
    >
      <TooltipTrigger asChild>
        {onClick ? (
          <button
            type="button"
            data-testid={testId}
            onClick={() => onClick(cell)}
            {...cellProps}
          />
        ) : (
          <div role="img" data-testid={testId} {...cellProps} />
        )}
      </TooltipTrigger>
      <TooltipContent
        data-testid="availability-strip-tooltip"
        data-has-data={cell.hasData ? "true" : "false"}
        data-probes={
          cell.hasData ? `${cell.successfulChecks}/${cell.totalChecks}` : undefined
        }
      >
        <div className="text-xs space-y-0.5">
          <p className="font-medium flex items-center gap-1.5 tabular-nums">
            <span
              className={cn(
                "inline-block h-2 w-2 rounded-full",
                availabilityDotClass(cell.status),
              )}
            />
            {headline}
            {/* Only when there IS data: for a no-data cell the status word is
                the headline, and printing it twice reads as a bug. */}
            {cell.hasData && (
              <span className="text-muted-foreground font-normal">
                {statusLabel}
              </span>
            )}
          </p>
          <p className="text-muted-foreground tabular-nums">
            {formatSpan(cell.periodStart, cell.periodEnd)}
          </p>
          {cell.hasData && (
            <p className="text-muted-foreground tabular-nums">
              {t("detail.availabilityStrip.probes", {
                up: cell.successfulChecks,
                total: cell.totalChecks,
              })}
            </p>
          )}
          {/* Only for a cell WITH data: a no-data cell's headline already
              says nothing was measured, and a "0%" there would be exactly the
              fabricated figure a no-data cell must never carry. */}
          {cell.hasData && coveragePct !== null && coveragePct < LOW_BUCKET_COVERAGE * 100 && (
            <p
              className="text-amber-600 dark:text-amber-400 tabular-nums"
              data-testid="availability-strip-coverage"
            >
              {t("detail.availabilityStrip.coverage", { pct: coveragePct })}
            </p>
          )}
        </div>
      </TooltipContent>
    </Tooltip>
  );
}

/**
 * A color-banded availability strip: one cell per bucket, oldest → newest.
 *
 * Purely presentational — pass already-bucketed cells in, no fetching. Cell
 * colour comes from the SERVER's `status` (uptimebar.Classify), the same
 * classifier the public status page uses, so this strip and the status page
 * cannot paint identical numbers differently. (The badge SVG keeps its own
 * four-tier scale on purpose — see `uptimebar.Classify`.) A `noData` cell is
 * gray: no data is a distinct third state, never a manufactured 100%.
 */
export function AvailabilityStrip({
  cells,
  className,
  testIdPrefix,
  height = "sm",
  probesPerSecond,
  measuredFrom,
  onCellClick,
}: AvailabilityStripProps) {
  return (
    <div
      className={cn("flex items-stretch gap-0.5", className)}
      data-testid={testIdPrefix}
    >
      {cells.map((cell, index) => (
        <StripCell
          key={cell.periodStart || index}
          cell={cell}
          height={height}
          onClick={onCellClick}
          testId={testIdPrefix ? `${testIdPrefix}-cell` : undefined}
          coveragePct={bucketCoveragePct(cell, probesPerSecond, { measuredFrom })}
        />
      ))}
    </div>
  );
}
