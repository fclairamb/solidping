import { describe, expect, it } from "vitest";
import type { MonitoringCoverageReport } from "@/api/hooks";
import {
  coverageLists,
  gapKey,
  isAllClear,
  reasonKey,
  ROW_LIMIT,
  visibleRows,
} from "./monitoring-coverage";

const summary = {
  checks: 0,
  checksPaged: 0,
  checksChannelOnly: 0,
  checksUnrouted: 0,
  policies: 0,
  policiesWithGaps: 0,
  policiesReachingNobody: 0,
  members: 0,
  membersUnreached: 0,
  checksDisabledInPeriod: 0,
  disabledSecondsTotal: 0,
};

function report(partial: Partial<MonitoringCoverageReport>): MonitoringCoverageReport {
  return {
    period: { from: "2026-01-01T00:00:00Z", to: "2026-02-01T00:00:00Z" },
    generatedAt: "2026-02-01T00:00:00Z",
    summary,
    checks: [],
    policies: [],
    members: [],
    disabledChecks: [],
    ...partial,
  };
}

const check = (uid: string, routing: "paged" | "channel_only" | "none") => ({
  checkUid: uid,
  name: uid,
  type: "http",
  routing,
  policySource: "none",
  channels: [],
});

const policy = (uid: string, gaps: number, unused: boolean) => ({
  policyUid: uid,
  name: uid,
  reachesPerson: gaps === 0,
  reachesAnyone: gaps === 0,
  gaps: Array.from({ length: gaps }, (_, i) => ({
    step: i + 1,
    kind: "empty_step" as const,
    detail: "",
  })),
  usedBy: { checks: unused ? 0 : 1, groups: 0, orgDefault: false },
  unused,
});

describe("visibleRows", () => {
  const rows = Array.from({ length: ROW_LIMIT + 1 }, (_, i) => i);

  it("cuts a long list unless asked for all", () => {
    expect(visibleRows(rows, false)).toHaveLength(ROW_LIMIT);
    expect(visibleRows(rows, true)).toHaveLength(ROW_LIMIT + 1);
  });

  it("keeps a short list whole", () => {
    expect(visibleRows([1, 2], false)).toEqual([1, 2]);
  });
});

describe("keys", () => {
  it("names the reason, no_policy when missing", () => {
    expect(reasonKey({ ...check("a", "none"), reason: "policy_reaches_no_person" })).toBe(
      "reason.policy_reaches_no_person",
    );
    expect(reasonKey(check("a", "none"))).toBe("reason.no_policy");
  });

  it("names the gap kind", () => {
    expect(gapKey({ step: 2, kind: "schedule_empty", detail: "" })).toBe("gaps.schedule_empty");
  });
});

describe("coverageLists", () => {
  it("splits checks, policies and members", () => {
    const lists = coverageLists(
      report({
        checks: [check("paged", "paged"), check("chan", "channel_only"), check("none", "none")],
        policies: [policy("ok", 0, false), policy("gap", 1, false), policy("idle", 0, true)],
        members: [
          {
            userUid: "u1",
            email: "a@acme.test",
            role: "admin",
            channels: [],
            emailFallbackOnly: true,
            coveredBy: "none",
            unreached: true,
            hasUnusedMethods: false,
          },
          {
            userUid: "u2",
            email: "b@acme.test",
            role: "user",
            channels: [],
            emailFallbackOnly: false,
            coveredBy: "org_default",
            unreached: false,
            hasUnusedMethods: false,
          },
        ],
      }),
    );
    expect(lists.unrouted.map((row) => row.checkUid)).toEqual(["none"]);
    expect(lists.channelOnly.map((row) => row.checkUid)).toEqual(["chan"]);
    expect(lists.policies.map((row) => row.policyUid)).toEqual(["gap"]);
    expect(lists.unusedPolicies.map((row) => row.policyUid)).toEqual(["idle"]);
    expect(lists.members.map((row) => row.userUid)).toEqual(["u1"]);
  });
});

describe("isAllClear", () => {
  it("is clear only when every count is zero", () => {
    expect(isAllClear(report({}))).toBe(true);
    expect(isAllClear(report({ summary: { ...summary, checksDisabledInPeriod: 1 } }))).toBe(false);
    expect(isAllClear(report({ summary: { ...summary, membersUnreached: 1 } }))).toBe(false);
  });
});
