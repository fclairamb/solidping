import type { TFunction } from "i18next";
import type {
  CapacityVerdict,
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

/** Badge variant of a verdict. */
export function verdictVariant(
  verdict: CapacityVerdict,
): "warning" | "default" | "success" | "secondary" {
  switch (verdict) {
    case "add":
      return "warning";
    case "remove":
      return "default";
    case "ok":
      return "success";
    default:
      return "secondary";
  }
}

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
