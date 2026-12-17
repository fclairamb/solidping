/**
 * The three separate states an operator juggles on the incident page, and the
 * one thing worth doing next. They move independently on purpose (see the
 * docs, "Checks, incidents, publications and updates"): the check follows the
 * probes, the incident follows people and the check, the publication follows
 * what customers are told.
 */
export type CheckLiveState = "up" | "down" | "degraded" | "unknown";
export type IncidentLiveState =
  | "active"
  | "acknowledged"
  | "snoozed"
  | "resolved";

export type NextAction =
  | "publish"
  | "postUpdate"
  | "resolvePublication"
  | "resolveIncident"
  | "none";

/** True while an ISO timestamp is still ahead of the clock. */
export function isInFuture(iso?: string): boolean {
  return !!iso && new Date(iso).getTime() > Date.now();
}

export function incidentLiveState(incident: {
  state?: string;
  acknowledgedAt?: string;
  snoozedUntil?: string;
}): IncidentLiveState {
  if (incident.state === "resolved") return "resolved";
  if (isInFuture(incident.snoozedUntil)) return "snoozed";
  return incident.acknowledgedAt ? "acknowledged" : "active";
}

export function checkLiveState(status?: string): CheckLiveState {
  if (status === "up") return "up";
  if (status === "down" || status === "error" || status === "timeout") {
    return "down";
  }
  if (status === "degraded") return "degraded";
  return "unknown";
}

/** The next suggested action, from the check, incident and publication states. */
export function nextAction(
  check: CheckLiveState,
  incident: IncidentLiveState,
  publicationStates: string[],
): NextAction {
  const open = publicationStates.filter((state) => state !== "resolved");

  if (publicationStates.length === 0) {
    return incident === "resolved" ? "none" : "publish";
  }
  if (open.length > 0) {
    // The check recovered (or the incident was closed): customers should hear
    // it. Otherwise keep them informed.
    if (check === "up" || incident === "resolved") return "resolvePublication";
    return "postUpdate";
  }
  return incident === "resolved" ? "none" : "resolveIncident";
}
