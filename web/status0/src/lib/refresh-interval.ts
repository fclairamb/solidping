/**
 * Public refresh cadence derived from the page's own `refreshIntervalSeconds`
 * (spec 2026-12-12-01). 0 means "off".
 */

/** Cadence used until the first payload says otherwise. */
export const DEFAULT_REFRESH_MS = 30_000;

/**
 * The refetch interval of the ordinary page: the page's value once known
 * (`false` when it is 0, i.e. off), the 30 s default before that. An explicit
 * `override` always wins.
 */
export function pageRefetchInterval(
  pageSeconds: number | undefined,
  override?: number,
): number | false {
  if (override !== undefined) return override;
  if (pageSeconds === undefined) return DEFAULT_REFRESH_MS;
  return pageSeconds > 0 ? pageSeconds * 1000 : false;
}

/**
 * TV mode: never poll more slowly than the page's interval. A page set to off
 * (0) does not stop TV polling: a wall screen that never refreshes is useless.
 */
export function capToPageInterval(
  adaptiveMs: number,
  pageSeconds: number | undefined,
): number {
  if (!pageSeconds || pageSeconds <= 0) return adaptiveMs;
  return Math.min(adaptiveMs, pageSeconds * 1000);
}
