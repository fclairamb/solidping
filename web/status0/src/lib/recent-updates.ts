import type { PublicIncidentUpdate } from "@/api/hooks";

/**
 * The "Recent updates" timeline minus what the active incidents already show.
 *
 * A thread update of an open publication is an ordinary status update row, so
 * the page's `recentUpdates` carries it AND the active incident's card renders
 * it: the same text twice. Dropping by uid keeps it in the incident card while
 * the publication is open; once it resolves it leaves `activeIncidents` and
 * shows in the timeline as history.
 */
export function withoutActiveIncidentUpdates<T extends { uid: string }>(
  recentUpdates: T[] | undefined,
  activeIncidents: { updates?: Pick<PublicIncidentUpdate, "uid">[] }[] | undefined,
): T[] {
  const shown = new Set<string>();
  for (const incident of activeIncidents ?? []) {
    for (const update of incident.updates ?? []) shown.add(update.uid);
  }
  return (recentUpdates ?? []).filter((update) => !shown.has(update.uid));
}
