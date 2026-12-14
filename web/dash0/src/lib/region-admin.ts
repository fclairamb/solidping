import type { RegionHealthRow, SystemRegionConfig } from "@/api/hooks";

/**
 * Server → Regions (spec 2026-12-14-01): one row per cloud region, joining the
 * declared list (GET /system/regions) with what serves it and what depends on
 * it (GET /system/regions/health).
 *
 * - online: a live worker or system agent is awake in the region;
 * - asleep: live, but every worker is dozing inside its declared idle window;
 * - offline: something depends on the region and nothing live serves it;
 * - idle: declared, nothing serves it and nothing needs it.
 */
export type RegionAdminStatus = "online" | "asleep" | "offline" | "idle";

export interface RegionAdminRow {
  slug: string;
  emoji: string;
  name: string;
  /** In the declared list. A row that is not was found only on checks, jobs or workers. */
  declared: boolean;
  isDefault: boolean;
  status: RegionAdminStatus;
  liveWorkers: number;
  awakeWorkers: number;
  lastWorkerSeenAt: string | null;
  checks: number;
  jobs: number;
  jobsOverdue: number;
}

export function regionAdminStatus(health: RegionHealthRow | undefined): RegionAdminStatus {
  if (!health) return "idle";
  if (health.liveWorkers > 0) return health.awakeWorkers > 0 ? "online" : "asleep";
  return health.checksReferencing > 0 || health.jobs > 0 ? "offline" : "idle";
}

/** Declared regions in their list order, then cloud slugs found elsewhere. */
export function regionAdminRows(
  config: SystemRegionConfig | undefined,
  health: RegionHealthRow[] | undefined,
): RegionAdminRow[] {
  const cloudHealth = (health ?? []).filter((row) => !row.slug.startsWith("@"));
  const bySlug = new Map(cloudHealth.map((row) => [row.slug, row]));
  const defaults = new Set(config?.defaultRegions ?? []);

  const toRow = (def: { slug: string; emoji: string; name: string }, declared: boolean): RegionAdminRow => {
    const row = bySlug.get(def.slug);
    return {
      slug: def.slug,
      emoji: def.emoji,
      name: def.name,
      declared,
      isDefault: defaults.has(def.slug),
      status: regionAdminStatus(row),
      liveWorkers: row?.liveWorkers ?? 0,
      awakeWorkers: row?.awakeWorkers ?? 0,
      lastWorkerSeenAt: row?.lastWorkerSeenAt ?? null,
      checks: row?.checksReferencing ?? 0,
      jobs: row?.jobs ?? 0,
      jobsOverdue: row?.jobsOverdue ?? 0,
    };
  };

  const declared = (config?.regions ?? []).map((def) => toRow(def, true));
  const known = new Set(declared.map((row) => row.slug));
  const undeclared = cloudHealth
    .filter((row) => !known.has(row.slug))
    .map((row) => toRow({ slug: row.slug, emoji: "", name: row.slug }, false));

  return [...declared, ...undeclared];
}

/** A row of the region list editor. `isNew` rows may still change their slug. */
export interface RegionDraft {
  slug: string;
  emoji: string;
  name: string;
  isDefault: boolean;
  isNew: boolean;
}

export const CLOUD_REGION_SLUG_RE = /^[a-z0-9][a-z0-9._-]{0,62}$/;

/** The first problem of a draft list, as an i18n key of `server:regions.edit`, or null. */
export function regionDraftProblem(drafts: RegionDraft[]): string | null {
  if (drafts.length === 0) return "noRegions";
  const seen = new Set<string>();
  for (const draft of drafts) {
    const slug = draft.slug.trim();
    if (!CLOUD_REGION_SLUG_RE.test(slug)) return "invalidSlug";
    if (seen.has(slug)) return "duplicateSlug";
    seen.add(slug);
  }
  return null;
}

/** The PUT /system/regions body of a draft list. */
export function regionConfigFromDrafts(drafts: RegionDraft[]): Omit<SystemRegionConfig, "managedByEnv"> {
  return {
    regions: drafts.map((d) => ({ slug: d.slug.trim(), emoji: d.emoji.trim(), name: d.name.trim() })),
    defaultRegions: drafts.filter((d) => d.isDefault).map((d) => d.slug.trim()),
  };
}
