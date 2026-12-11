import type { TFunction } from "i18next";
import type {
  RegionCapacity,
  RegionDefinition,
} from "@/api/hooks";
import { regionDisplayLabel } from "@/lib/region-label";

// TARGET_UTILIZATION mirrors review.TargetUtilization on the server: the share
// of the usable runners the busiest second may use before "add" is advised.
export const TARGET_UTILIZATION = 0.7;

/** Label of a job region: region-less jobs run on any shared worker. */
export function capacityRegionLabel(
  t: TFunction,
  regions: RegionDefinition[] | undefined,
  slug: string,
): string {
  return slug === "" ? t("server:capacity.anyRegion") : regionDisplayLabel(regions, slug);
}

/** What the badge of a region says. */
export type CapacityStatus = "add" | "oversized" | "ok" | "unknown";

/**
 * The status shown for a region: "oversized" covers both a worker that can go
 * (verdict remove) and a pool far above the need (advice lower_pool, whose
 * verdict stays ok so that it never raises the banner).
 */
export function capacityStatus(
  sizing: Pick<RegionCapacity, "verdict" | "adviceCode">,
): CapacityStatus {
  if (sizing.verdict === "remove" || sizing.adviceCode === "lower_pool") {
    return "oversized";
  }
  return sizing.verdict;
}

/** Badge variant of a status. */
export function statusVariant(
  status: CapacityStatus,
): "warning" | "default" | "success" | "secondary" {
  switch (status) {
    case "add":
      return "warning";
    case "oversized":
      return "default";
    case "ok":
      return "success";
    default:
      return "secondary";
  }
}

/** The docs page on right-sizing workers. */
export const WORKER_SIZING_DOCS = "/docs/configuration/worker-sizing";

/** Runners left to normal checks once the fast lane has its reserve. */
export function usableRunners(sizing: Pick<RegionCapacity, "capacity" | "fastLaneReserved">): number {
  return Math.max(0, sizing.capacity - sizing.fastLaneReserved);
}

/** Peak load as a share of the usable runners, null when there are none. */
export function peakUtilization(sizing: RegionCapacity): number | null {
  const usable = usableRunners(sizing);
  return usable > 0 ? sizing.peakBusy / usable : null;
}

/** Second of the hour as mm:ss. */
export function formatSecondOfHour(second: number): string {
  const minutes = Math.floor(second / 60);
  const seconds = second % 60;
  return `${String(minutes).padStart(2, "0")}:${String(seconds).padStart(2, "0")}`;
}

/**
 * The advice in the dashboard language, from its code and numbers. A server
 * that predates the codes only sends the English sentence: show it as is.
 */
export function adviceText(t: TFunction, sizing: RegionCapacity): string {
  switch (sizing.adviceCode) {
    case "no_worker":
      return t("server:capacity.advice.noWorker");
    case "pool_unreported":
      return t("server:capacity.advice.poolUnreported");
    case "raise_pool":
      return t("server:capacity.advice.raisePool", {
        count: sizing.workers,
        pool: sizing.poolPerWorker ?? sizing.recommendedCapacity,
      });
    case "add_worker":
      return t("server:capacity.advice.addWorker", {
        runners: sizing.recommendedCapacity,
      });
    case "remove_worker":
      return t("server:capacity.advice.removeWorker", {
        remaining: sizing.capacityWithoutLargest ?? 0,
        needed: sizing.neededWithoutLargest ?? 0,
      });
    case "lower_pool":
      return t("server:capacity.advice.lowerPool", {
        pool: sizing.poolPerWorker ?? sizing.recommendedCapacity,
      });
    case "ok":
      return t("server:capacity.advice.ok");
    default:
      return sizing.advice;
  }
}
