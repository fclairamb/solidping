import type { Event } from "@/api/hooks";

interface CheckReference {
  checkUid?: string;
  checkName?: string;
  checkSlug?: string;
}

/**
 * The check's uid when the check still exists, undefined otherwise.
 *
 * `checkUid` alone does not say so: the API keeps it on the incident for good,
 * even once the check is deleted. The name and the slug are read from the live
 * check, so having neither means it is gone, and a link to its page or a
 * request for it would answer 404.
 */
export function liveCheckUid(ref: CheckReference): string | undefined {
  return ref.checkName || ref.checkSlug ? ref.checkUid : undefined;
}

/**
 * The name (else the slug) the check had, read from the incident's events:
 * their payload is written when they happen, so it outlives the check. Events
 * come newest first, which makes this the last known one.
 */
export function lastKnownCheckName(
  events: Event[] | undefined,
  checkUid: string | undefined,
): string | undefined {
  // An incident's events can be about another check (a group's member).
  const payloads = (events ?? [])
    .map((event) => event.payload)
    .filter((payload) => !!checkUid && payload?.check_uid === checkUid);
  for (const key of ["check_name", "check_slug"]) {
    for (const payload of payloads) {
      const value = payload?.[key];
      if (typeof value === "string" && value) return value;
    }
  }
  return undefined;
}
