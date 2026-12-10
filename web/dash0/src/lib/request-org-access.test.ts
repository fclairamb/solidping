import { describe, expect, it } from "vitest";
import { ApiError } from "@/api/client";
import { membershipRequestOutcome } from "./request-org-access";

describe("membershipRequestOutcome", () => {
  const cases: { name: string; error: unknown; want: string }[] = [
    { name: "a created request", error: null, want: "sent" },
    {
      name: "an org that does not exist",
      error: new ApiError("Organization not found", "ORGANIZATION_NOT_FOUND", undefined, 404),
      want: "notFound",
    },
    {
      name: "a request already pending",
      error: new ApiError("pending", "REQUEST_PENDING", undefined, 409),
      want: "pending",
    },
    {
      name: "an org that takes no requests",
      error: new ApiError("no", "ORG_NOT_ACCEPTING_REQUESTS", undefined, 403),
      want: "notAccepted",
    },
    {
      name: "a recent rejection",
      error: new ApiError("wait", "REQUEST_COOLDOWN_ACTIVE", undefined, 409),
      want: "cooldown",
    },
    {
      name: "already a member",
      error: new ApiError("member", "ALREADY_A_MEMBER", undefined, 409),
      want: "alreadyMember",
    },
    {
      name: "any other API error",
      error: new ApiError("boom", "INTERNAL_ERROR", undefined, 500),
      want: "failed",
    },
    { name: "a network error", error: new TypeError("Failed to fetch"), want: "failed" },
  ];

  for (const c of cases) {
    it(c.name, () => {
      expect(membershipRequestOutcome(c.error)).toBe(c.want);
    });
  }
});
