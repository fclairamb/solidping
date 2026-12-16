// Audit log retention of an organization (spec 2026-12-16-32). The server
// keeps audit events `defaultDays` (0 = for ever); an owner may keep theirs
// longer, up to `maxDays`.

const DAY_MS = 24 * 60 * 60 * 1000;

/** The presets offered next to the input: 1, 2 and 3 years, capped by the maximum. */
export const RETENTION_PRESETS = [365, 730, 1095] as const;

export type RetentionMode = "forever" | "fixed" | "raisable";

/** What the settings card can offer: nothing (kept for ever, or no raise allowed) or an input. */
export function retentionMode(defaultDays: number, maxDays: number): RetentionMode {
  if (defaultDays <= 0) return "forever";
  if (maxDays <= defaultDays) return "fixed";
  return "raisable";
}

/** The presets an owner may pick: at least the server window, at most the maximum. */
export function retentionPresets(defaultDays: number, maxDays: number): number[] {
  return RETENTION_PRESETS.filter((days) => days >= defaultDays && days <= maxDays);
}

/**
 * The value the API takes for a wanted retention: 0 (back to the server
 * window) for the window itself, the number of days otherwise.
 */
export function retentionRequestValue(days: number, defaultDays: number): number {
  return days === defaultDays ? 0 : days;
}

/** The oldest instant still kept, or null when events are kept for ever. */
export function retentionHorizon(days: number, now: Date): Date | null {
  if (days <= 0) return null;
  return new Date(now.getTime() - days * DAY_MS);
}

/**
 * Whether the audit log of a period that starts at `from` (YYYY-MM-DD, local
 * midnight) is still complete. False when part of it was already deleted.
 */
export function periodCovered(from: string, days: number, now: Date): boolean {
  const horizon = retentionHorizon(days, now);
  if (!horizon || !from) return true;
  const [year, month, day] = from.split("-").map(Number);
  return new Date(year, month - 1, day) >= horizon;
}
