import type { OpenPublication } from "@/api/hooks";

/** Open publications grouped by the internal incident they track. */
export function publicationsByIncident(
  open: OpenPublication[],
): Map<string, OpenPublication[]> {
  const byIncident = new Map<string, OpenPublication[]>();
  for (const entry of open) {
    const uid = entry.publication.incidentUid;
    if (!uid) continue;
    byIncident.set(uid, [...(byIncident.get(uid) ?? []), entry]);
  }
  return byIncident;
}

/**
 * The public entries that no active incident stands for: those whose incident
 * has resolved (`stale`), and those declared on the page without an incident.
 * Any other entry belongs to an active incident, listed or beyond the card's
 * page, so it is not an issue of its own.
 */
export function publicOnlyIssues(open: OpenPublication[]): OpenPublication[] {
  return open.filter(
    ({ publication }) =>
      publication.state !== "resolved" &&
      (publication.stale === true || !publication.incidentUid),
  );
}
