import { ApiError, apiFetch } from "@/api/client";

/**
 * What came of asking to join an org the session landed on without access
 * (solidping-business#150). Each value maps to one `accessRedirect.*` message.
 */
export type OrgAccessRequestOutcome =
  | "sent"
  | "notFound"
  | "pending"
  | "notAccepted"
  | "cooldown"
  | "alreadyMember"
  | "failed";

/**
 * Maps the answer of `POST /api/v1/auth/membership-requests` to an outcome.
 * `null` is a success; anything else is the thrown error.
 *
 * The button is only offered for an org that exists, but the org can be
 * deleted in between: the endpoint then answers 404 ORGANIZATION_NOT_FOUND.
 */
export function membershipRequestOutcome(error: unknown): OrgAccessRequestOutcome {
  if (error === null) return "sent";
  if (!(error instanceof ApiError)) return "failed";

  switch (error.code) {
    case "ORGANIZATION_NOT_FOUND":
      return "notFound";
    case "REQUEST_PENDING":
      return "pending";
    case "ORG_NOT_ACCEPTING_REQUESTS":
      return "notAccepted";
    case "REQUEST_COOLDOWN_ACTIVE":
      return "cooldown";
    case "ALREADY_A_MEMBER":
      return "alreadyMember";
    default:
      return "failed";
  }
}

/** Files a membership request for `orgSlug` and reports what came of it. */
export async function requestOrgAccess(orgSlug: string): Promise<OrgAccessRequestOutcome> {
  try {
    await apiFetch("/api/v1/auth/membership-requests", {
      method: "POST",
      body: JSON.stringify({ orgSlug }),
    });
    return membershipRequestOutcome(null);
  } catch (error) {
    return membershipRequestOutcome(error);
  }
}
