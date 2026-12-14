import { describe, expect, it } from "vitest";

import type { RegionHealthRow } from "@/api/hooks";
import {
  regionAdminRows,
  regionAdminStatus,
  regionConfigFromDrafts,
  regionDraftProblem,
} from "@/lib/region-admin";

function health(slug: string, over: Partial<RegionHealthRow> = {}): RegionHealthRow {
  return {
    slug,
    declared: true,
    liveWorkers: 0,
    awakeWorkers: 0,
    lastWorkerSeenAt: null,
    checksReferencing: 0,
    jobs: 0,
    jobsOverdue: 0,
    oldestOverdueAt: null,
    ghost: false,
    ...over,
  };
}

describe("regionAdminStatus", () => {
  it("tells online, asleep, offline and idle apart", () => {
    expect(regionAdminStatus(health("a", { liveWorkers: 1, awakeWorkers: 1 }))).toBe("online");
    expect(regionAdminStatus(health("a", { liveWorkers: 1, awakeWorkers: 0 }))).toBe("asleep");
    expect(regionAdminStatus(health("a", { checksReferencing: 1 }))).toBe("offline");
    expect(regionAdminStatus(health("a", { jobs: 2 }))).toBe("offline");
    expect(regionAdminStatus(health("a"))).toBe("idle");
    expect(regionAdminStatus(undefined)).toBe("idle");
  });
});

describe("regionAdminRows", () => {
  it("keeps the declared order, flags defaults and appends undeclared cloud slugs", () => {
    const rows = regionAdminRows(
      {
        regions: [
          { slug: "paris", emoji: "🇫🇷", name: "Paris" },
          { slug: "kansas-city", emoji: "🇺🇸", name: "Kansas City" },
        ],
        defaultRegions: ["paris"],
      },
      [
        health("kansas-city", { checksReferencing: 1, jobs: 1, lastWorkerSeenAt: "2026-12-14T13:31:00Z" }),
        health("paris", { liveWorkers: 2, awakeWorkers: 2 }),
        health("ghost-town", { declared: false, jobs: 3 }),
        health("@office", { organization: "acme", liveWorkers: 1, awakeWorkers: 1 }),
      ],
    );

    expect(rows.map((r) => [r.slug, r.status, r.declared, r.isDefault])).toEqual([
      ["paris", "online", true, true],
      ["kansas-city", "offline", true, false],
      ["ghost-town", "offline", false, false],
    ]);
    expect(rows[1].lastWorkerSeenAt).toBe("2026-12-14T13:31:00Z");
  });
});

describe("region drafts", () => {
  const draft = (slug: string, isDefault = false) => ({
    slug,
    emoji: "",
    name: slug,
    isDefault,
    isNew: true,
  });

  it("finds the first problem", () => {
    expect(regionDraftProblem([])).toBe("noRegions");
    expect(regionDraftProblem([draft("Paris")])).toBe("invalidSlug");
    expect(regionDraftProblem([draft("@office")])).toBe("invalidSlug");
    expect(regionDraftProblem([draft("paris"), draft("paris")])).toBe("duplicateSlug");
    expect(regionDraftProblem([draft("paris"), draft("us-1")])).toBeNull();
  });

  it("builds the request body", () => {
    expect(regionConfigFromDrafts([draft(" paris ", true), draft("us-1")])).toEqual({
      regions: [
        { slug: "paris", emoji: "", name: " paris ".trim() },
        { slug: "us-1", emoji: "", name: "us-1" },
      ],
      defaultRegions: ["paris"],
    });
  });
});
