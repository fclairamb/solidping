import type { ResponseTimeSeries } from "@/api/hooks";

/**
 * The label of a response-time series' region: "<emoji> <name>" when the
 * backend resolved a name, else the stored slug, else `unknown` (the caller's
 * translated "Unknown region").
 */
export function regionDisplay(
  series: Pick<ResponseTimeSeries, "region" | "regionName" | "regionEmoji">,
  unknown: string,
): string {
  const name = series.regionName?.trim();
  if (name) {
    const emoji = series.regionEmoji?.trim();
    return emoji ? `${emoji} ${name}` : name;
  }
  return series.region || unknown;
}
