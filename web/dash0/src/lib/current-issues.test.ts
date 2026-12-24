import { describe, expect, it } from "vitest";
import type { OpenPublication } from "@/api/hooks";
import { publicationsByIncident, publicOnlyIssues } from "./current-issues";

function entry(
  uid: string,
  overrides: Partial<OpenPublication["publication"]> = {},
): OpenPublication {
  return {
    page: { uid: "page-1", name: "Public status" },
    publication: { uid, statusPageUid: "page-1", state: "investigating", ...overrides },
  } as OpenPublication;
}

describe("current issues", () => {
  const live = entry("live", { incidentUid: "inc-1" });
  const second = entry("second", { incidentUid: "inc-1" });
  const stale = entry("stale", { incidentUid: "inc-2", stale: true });
  const declared = entry("declared");
  const closed = entry("closed", { state: "resolved" });

  it("keeps only the entries no active incident stands for", () => {
    expect(publicOnlyIssues([live, stale, declared, closed])).toEqual([
      stale,
      declared,
    ]);
  });

  it("groups the entries of an incident, whatever the page", () => {
    const map = publicationsByIncident([live, second, stale, declared]);
    expect(map.get("inc-1")).toEqual([live, second]);
    expect([...map.keys()]).toEqual(["inc-1", "inc-2"]);
  });
});
