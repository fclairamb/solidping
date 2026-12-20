import type { TFunction } from "i18next";
import type {
  RegionCapacity,
  RegionDefinition,
} from "@/api/hooks";
import { regionDisplayLabel } from "@/lib/region-label";

// WARN_UTILIZATION mirrors review.WarnUtilization on the server: the share of
// the runners the busiest second may use before "add" is advised. The
// recommended runners (review.HeadroomFactor) hold twice the peak.
export const WARN_UTILIZATION = 0.7;

/**
 * Label of a job region: region-less jobs run on any shared worker. A private
 * region is org-relative, so it names its organization; `regions` are the
 * definitions of `currentOrg` and only name a private region of that org.
 */
export function capacityRegionLabel(
  t: TFunction,
  regions: RegionDefinition[] | undefined,
  slug: string,
  organization?: string,
  currentOrg?: string,
): string {
  if (slug === "") {
    return t("server:capacity.anyRegion");
  }
  if (!organization) {
    return regionDisplayLabel(regions, slug);
  }
  const label = organization === currentOrg ? regionDisplayLabel(regions, slug) : slug;
  return `${label} · ${organization}`;
}

/** A unique, stable id of a sizing row: a private region with its org. */
export function capacityRegionId(sizing: { region: string; organization?: string }): string {
  if (sizing.region === "") {
    return "any";
  }
  return sizing.organization ? `${sizing.region}-${sizing.organization}` : sizing.region;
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
export const WORKER_SIZING_DOCS = "https://docs.solidping.io/configuration/worker-sizing";

/**
 * Runners slow checks may use: the fast-check reserve is kept from them. Fast
 * checks may use every runner, the reserve included.
 */
export function slowRunners(sizing: Pick<RegionCapacity, "capacity" | "fastLaneReserved">): number {
  return Math.max(0, sizing.capacity - sizing.fastLaneReserved);
}

/** Peak load as a share of all the runners, null when there are none. */
export function peakUtilization(sizing: Pick<RegionCapacity, "capacity" | "peakBusy">): number | null {
  return sizing.capacity > 0 ? sizing.peakBusy / sizing.capacity : null;
}

/**
 * Slow-lane peak as a share of the runners slow checks may use. Null when no
 * runner is reserved for fast checks (it is then the peak against the same
 * runners, already shown), when none is left to slow checks, or when the
 * server predates the slow-lane peak.
 */
export function slowPeakUtilization(sizing: RegionCapacity): number | null {
  const usable = slowRunners(sizing);
  if (sizing.fastLaneReserved <= 0 || usable <= 0 || sizing.slowPeakBusy === undefined) {
    return null;
  }
  return sizing.slowPeakBusy / usable;
}

/**
 * Ticks of a value axis from 0 to at least top: 0, step, 2 × step… with a
 * step of 1, 2 or 5 × 10^n so that there are about `count` of them.
 */
export function axisTicks(top: number, count = 4): number[] {
  if (!(top > 0)) {
    return [0, 1];
  }
  const raw = top / count;
  const magnitude = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 5, 10].map((m) => m * magnitude).find((s) => s >= raw) ?? 10 * magnitude;
  const ticks: number[] = [];
  for (let v = 0; v < top + step - 1e-9; v += step) {
    ticks.push(Math.round(v * 1e6) / 1e6);
  }
  return ticks;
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
