// Discovery from a check (spec 2026-12-19-04): the pure helpers behind the
// Discovery section of the check form, the "From checks" list and the cards
// of the check page. The settings live in the generic `discovery` config key
// of a check (spec 2026-12-19-02): `{ period, goneAfter }`, on when present.

import type {
  DiscoveredCheck,
  DiscoveredCheckState,
  DiscoverySourceRegion,
  RegionDefinition,
} from "@/api/hooks";

/**
 * The check types that list what their target holds (spec 2026-12-19-05),
 * offered by "New listing check". A lan-scan check is pointless without its
 * listing, so its form starts with discovery on.
 */
export const LISTING_CHECK_TYPES = ["lan-scan", "docker", "kubernetes", "freebox_line", "pterodactyl"] as const;

/** The types whose new check starts with discovery on. */
export const DISCOVERY_ON_BY_DEFAULT = new Set<string>(["lan-scan"]);

/** The config key holding the discovery settings of a check. */
export const DISCOVERY_CONFIG_KEY = "discovery";

/** The periods the form offers, as Go durations, with their length in minutes. */
export const DISCOVERY_PERIODS = [
  { value: "5m", minutes: 5 },
  { value: "15m", minutes: 15 },
  { value: "1h", minutes: 60 },
  { value: "6h", minutes: 360 },
  { value: "24h", minutes: 1440 },
] as const;

export const DEFAULT_DISCOVERY_PERIOD = "15m";
export const MIN_GONE_AFTER = 1;
export const MAX_GONE_AFTER = 30;
/** The default of a type that does not declare one (server fallbackGoneAfter). */
export const FALLBACK_GONE_AFTER = 2;

/**
 * When a check lists (spec 2026-12-19-05): every period, or only when an admin
 * asks ("Discover now"). A manual check never flags anything gone.
 */
export type DiscoverySchedule = "periodic" | "manual";

/**
 * What a listing does with what it finds (spec 2026-12-22-01): only suggest
 * checks, or create them for the labelled containers or for all of them.
 */
export type DiscoveryAutoCreate = "off" | "labeled" | "all";
export const DISCOVERY_AUTO_CREATE_MODES: DiscoveryAutoCreate[] = ["off", "labeled", "all"];

export interface DiscoveryFormSettings {
  enabled: boolean;
  schedule: DiscoverySchedule;
  /** One of DISCOVERY_PERIODS, or the stored value when it is another one. */
  period: string;
  goneAfter: number;
  /** Absent: "off". */
  autoCreate?: DiscoveryAutoCreate;
  /** Where the published ports of the containers answer. */
  address?: string;
}

/** goDurationMinutes reads a Go duration ("15m", "1h", "1h30m", "900s") in minutes. */
export function goDurationMinutes(value: string): number | null {
  const re = /(\d+(?:\.\d+)?)(h|m|s)/g;
  let total = 0;
  let consumed = 0;
  let match: RegExpExecArray | null;
  while ((match = re.exec(value)) !== null) {
    const amount = Number(match[1]);
    total += match[2] === "h" ? amount * 60 : match[2] === "m" ? amount : amount / 60;
    consumed += match[0].length;
  }
  if (consumed === 0 || consumed !== value.length) return null;
  return total;
}

/** canonicalPeriod maps a stored duration to the form's value for it ("1h0m0s" → "1h"). */
function canonicalPeriod(value: unknown): string {
  if (typeof value !== "string" || value === "") return DEFAULT_DISCOVERY_PERIOD;
  const minutes = goDurationMinutes(value);
  const known = DISCOVERY_PERIODS.find((p) => p.minutes === minutes);
  return known ? known.value : value;
}

/**
 * discoverySettingsFrom reads the form state from a check config. A config
 * without the key, or with `enabled: false`, is off; the period and
 * "Gone after" then carry their defaults.
 */
export function discoverySettingsFrom(
  config: Record<string, unknown> | undefined,
  defaultGoneAfter?: number,
): DiscoveryFormSettings {
  const raw = config?.[DISCOVERY_CONFIG_KEY];
  const fallback = defaultGoneAfter && defaultGoneAfter > 0 ? defaultGoneAfter : FALLBACK_GONE_AFTER;
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) {
    return {
      enabled: false,
      schedule: "periodic",
      period: DEFAULT_DISCOVERY_PERIOD,
      goneAfter: fallback,
    };
  }
  const obj = raw as Record<string, unknown>;
  const goneAfter =
    typeof obj.goneAfter === "number" && obj.goneAfter > 0 ? obj.goneAfter : fallback;
  return {
    enabled: obj.enabled !== false,
    schedule: obj.schedule === "manual" ? "manual" : "periodic",
    period: canonicalPeriod(obj.period),
    goneAfter,
    ...(obj.autoCreate === "labeled" || obj.autoCreate === "all" ? { autoCreate: obj.autoCreate } : {}),
    ...(typeof obj.address === "string" && obj.address !== "" ? { address: obj.address } : {}),
  };
}

/** createsChecks tells whether the listings of a check create checks: never those of a manual one. */
export function createsChecks(settings: DiscoveryFormSettings): boolean {
  return (
    settings.enabled &&
    settings.schedule === "periodic" &&
    (settings.autoCreate === "labeled" || settings.autoCreate === "all")
  );
}

/**
 * discoveryConfigValue is what the form writes in the key: undefined when off.
 * A manual check carries no period, "Gone after" nor automatic creation: the
 * server refuses them. The keys of the automatic creation are written only for
 * a type that has it.
 */
export function discoveryConfigValue(
  settings: DiscoveryFormSettings,
  supportsAutoCreate = false,
): Record<string, unknown> | undefined {
  if (!settings.enabled) return undefined;
  const address = settings.address?.trim();
  const shared = supportsAutoCreate && address ? { address } : {};
  if (settings.schedule === "manual") return { schedule: "manual", ...shared };
  return {
    period: settings.period,
    goneAfter: settings.goneAfter,
    ...(supportsAutoCreate && createsChecks(settings) ? { autoCreate: settings.autoCreate } : {}),
    ...shared,
  };
}

/**
 * isDockerSocket tells a Docker host that is a socket: the address where the
 * published ports answer is then unknown. An empty host is the default socket.
 */
export function isDockerSocket(host: string | undefined): boolean {
  const value = (host ?? "").trim().toLowerCase();
  // A config reference can hold either.
  return !value.startsWith("tcp://") && !value.includes("${");
}

/** clampGoneAfter keeps "Gone after" within 1..30, an empty input at the minimum. */
export function clampGoneAfter(value: number): number {
  if (!Number.isFinite(value)) return MIN_GONE_AFTER;
  return Math.min(MAX_GONE_AFTER, Math.max(MIN_GONE_AFTER, Math.round(value)));
}

/**
 * goneAfterMinutes is the time a thing must be absent before it is flagged
 * gone: goneAfter listings in a row, one per period.
 */
export function goneAfterMinutes(period: string, goneAfter: number): number | null {
  const minutes = goDurationMinutes(period);
  return minutes === null ? null : minutes * goneAfter;
}

/** How the regions of a check stand with the listings of discovery. */
export interface DiscoveryRegionStatus {
  /** The private regions of the check. */
  privateRegions: string[];
  /** The private regions whose agents report no `check-discovery` capability. */
  incapable: string[];
}

/**
 * discoveryRegionStatus finds the private regions a check runs in whose live
 * agents do not report the capability `check-discovery`: no agent there will
 * list. "unknown" (an older server, or no live agent) is not flagged.
 */
export function discoveryRegionStatus(
  selectedRegions: string[],
  availableRegions: RegionDefinition[] | undefined,
): DiscoveryRegionStatus {
  const privateRegions = selectedRegions.filter((r) => r.startsWith("@"));
  const bySlug = new Map((availableRegions ?? []).map((r) => [r.slug, r]));
  const incapable = privateRegions.filter(
    (slug) => bySlug.get(slug)?.capabilities?.["check-discovery"] === "no",
  );
  return { privateRegions, incapable };
}

/** The states of a discovered row, in tab order. */
export const DISCOVERED_STATES: DiscoveredCheckState[] = ["new", "promoted", "gone", "dismissed"];

/** rowState reads the state of a row, deriving it on an answer without one. */
export function rowState(row: DiscoveredCheck): DiscoveredCheckState {
  if (row.state) return row.state;
  if (row.dismissedAt) return "dismissed";
  if (row.goneAt) return "gone";
  if (row.promotedToCheckUid) return "promoted";
  return "new";
}

/** One solidping.* label of a container discovery could not use. */
export interface ContainerLabelError {
  /** Absent when the error is about the labels as a whole. */
  label?: string;
  code: string;
}

/**
 * labelErrors reads the label errors of the rows of a container. Each row
 * carries those of the whole container, so they are listed once.
 */
export function labelErrors(checks: DiscoveredCheck[]): ContainerLabelError[] {
  const byKey = new Map<string, ContainerLabelError>();
  for (const check of checks) {
    const raw = check.metadata?.labelErrors;
    if (!Array.isArray(raw)) continue;
    for (const item of raw as Partial<ContainerLabelError>[]) {
      if (typeof item?.code !== "string") continue;
      const label = typeof item.label === "string" && item.label !== "" ? item.label : undefined;
      byKey.set(`${label ?? ""} ${item.code}`, { label, code: item.code });
    }
  }
  return Array.from(byKey.values());
}

/** sumCounts adds the counts of the regions of a source, by state. */
export function sumCounts(regions: DiscoverySourceRegion[]): Record<DiscoveredCheckState, number> {
  const out: Record<DiscoveredCheckState, number> = { new: 0, promoted: 0, gone: 0, dismissed: 0 };
  for (const region of regions) {
    for (const state of DISCOVERED_STATES) out[state] += region.counts?.[state] ?? 0;
  }
  return out;
}

/** The listing state of a source in a region, as one word for its badge. */
export type ListingHealth = "ok" | "notListing" | "limited" | "incomplete" | "pending";

/** The errors of a listing that went well, but could not do all it is asked (spec 2026-12-22-01). */
const LISTING_WARNINGS = new Set(["check_quota_reached", "agent_outdated"]);

/**
 * listingHealth reads the state of a region's listing: "notListing" with an
 * error, "limited" when it listed but could not create or pause checks,
 * "incomplete" when the last listing was partial, "pending" before
 * the first one ends, "ok" otherwise.
 */
export function listingHealth(region: DiscoverySourceRegion): ListingHealth {
  if (region.error) return LISTING_WARNINGS.has(region.error) ? "limited" : "notListing";
  if (!region.lastSucceededAt) return "pending";
  if (region.complete === false) return "incomplete";
  return "ok";
}

/** The newest listing start of a source, to see a "Discover now" land. */
export function latestListingMark(regions: DiscoverySourceRegion[] | undefined): string {
  return (regions ?? [])
    .map((r) => `${r.region}:${r.lastStartedAt ?? ""}:${r.lastSucceededAt ?? ""}:${r.error ?? ""}`)
    .join("|");
}

/** isDiscoveryHistoryVersion tells a version written by discovery (spec 2026-12-19-03). */
export function isDiscoveryHistoryVersion(version: { origin: string; reason?: string }): boolean {
  return version.origin === "system" && (version.reason ?? "").startsWith("discovery:");
}
