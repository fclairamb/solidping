import { describe, expect, it } from "vitest";
import { draftChanges, impactDotClass } from "./publication-components";

describe("draftChanges (spec 2026-12-03-03)", () => {
  it("sends only what changed", () => {
    expect(
      draftChanges(
        { api: "major_outage", web: "degraded_performance" },
        { api: "degraded_performance", web: "degraded_performance" },
        true,
      ),
    ).toEqual([{ resourceUid: "api", impact: "degraded_performance" }]);
  });

  it("removes a component dropped from the draft when asked to", () => {
    expect(draftChanges({ api: "major_outage" }, {}, true)).toEqual([
      { resourceUid: "api", impact: "operational" },
    ]);
    expect(draftChanges({ api: "major_outage" }, {}, false)).toEqual([]);
  });

  it("adds a component that was not affected yet", () => {
    expect(draftChanges({}, { db: "partial_outage" }, false)).toEqual([
      { resourceUid: "db", impact: "partial_outage" },
    ]);
  });

  it("colors partial outage orange, between amber and red", () => {
    expect(impactDotClass("degraded_performance")).toBe("bg-status-warning");
    expect(impactDotClass("partial_outage")).toBe("bg-status-partial");
    expect(impactDotClass("major_outage")).toBe("bg-status-error");
    expect(impactDotClass("operational")).toBe("bg-status-ok");
  });
});
