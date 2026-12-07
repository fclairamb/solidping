/**
 * @vitest-environment jsdom
 *
 * Unit tests for the aggregated component helpers (issue #1273): which draft
 * is complete, the request each source sends, how an existing resource is
 * edited (a deleted hand-picked check is dropped), and the row diagnostics.
 */
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import "@/i18n";
import type { StatusPageResource } from "@/api/hooks";
import { AggregateMembershipAlert } from "./aggregate-target";
import {
  aggregateDraftComplete,
  aggregateDraftFromResource,
  aggregateNeedsPublicName,
  aggregateRequest,
  emptyAggregateDraft,
} from "./aggregate-draft";

afterEach(cleanup);

describe("aggregate drafts", () => {
  it("needs a group, or a rule and a public name", () => {
    const draft = emptyAggregateDraft();
    expect(draft.source).toBe("group");
    expect(aggregateDraftComplete(draft)).toBe(false);
    expect(aggregateNeedsPublicName(draft)).toBe(false);
    expect(aggregateDraftComplete({ ...draft, groupUid: "g1" })).toBe(true);

    const labels = { ...draft, source: "labels" as const, labels: { tier: "core" } };
    expect(aggregateNeedsPublicName(labels)).toBe(true);
    expect(aggregateDraftComplete(labels)).toBe(false);
    expect(aggregateDraftComplete({ ...labels, publicName: "  " })).toBe(false);
    expect(aggregateDraftComplete({ ...labels, publicName: "Core" })).toBe(true);
    expect(aggregateDraftComplete({ ...labels, labels: {}, publicName: "Core" })).toBe(false);

    const checks = { ...draft, source: "checks" as const, publicName: "Core" };
    expect(aggregateDraftComplete(checks)).toBe(false);
    expect(aggregateDraftComplete({ ...checks, checkUids: ["c1"] })).toBe(true);
  });

  it("sends the request of its source", () => {
    const draft = emptyAggregateDraft();
    expect(aggregateRequest({ ...draft, groupUid: "g1" })).toEqual({ checkGroupUid: "g1" });
    expect(
      aggregateRequest({ ...draft, source: "labels", labels: { tier: "core" }, publicName: " Core " }),
    ).toEqual({ selector: { labels: { tier: "core" } }, publicName: "Core" });
    expect(
      aggregateRequest({ ...draft, source: "checks", checkUids: ["c1", "c2"], publicName: "Core" }),
    ).toEqual({ selector: { checkUids: ["c1", "c2"] }, publicName: "Core" });
  });

  it("edits an existing resource from its stored target", () => {
    const base: StatusPageResource = { uid: "r1", position: 1, publicName: "Core" };

    const group = aggregateDraftFromResource({
      ...base,
      checkGroupUid: "g1",
      check: { name: "Databases", type: "", status: "up" },
    });
    expect(group.source).toBe("group");
    expect(group.groupUid).toBe("g1");
    expect(group.groupLabel).toBe("Databases");

    const labels = aggregateDraftFromResource({ ...base, selector: { labels: { tier: "core" } } });
    expect(labels.source).toBe("labels");
    expect(labels.labels).toEqual({ tier: "core" });
    expect(labels.publicName).toBe("Core");

    const checks = aggregateDraftFromResource({
      ...base,
      selector: { checkUids: ["c1", "c2"] },
      selectorMissingCheckUids: ["c2"],
    });
    expect(checks.source).toBe("checks");
    expect(checks.checkUids).toEqual(["c1"]);

    const check = aggregateDraftFromResource({ uid: "r2", position: 1, checkUid: "c1" });
    expect(check.source).toBe("group");
    expect(check.publicName).toBe("");
  });
});

describe("AggregateMembershipAlert", () => {
  const aggregate: StatusPageResource = {
    uid: "r1",
    position: 1,
    selector: { labels: { tier: "core" } },
  };

  it("renders nothing for a check resource or a healthy aggregate", () => {
    render(<AggregateMembershipAlert resource={{ uid: "r2", position: 1, checkUid: "c1" }} />);
    render(<AggregateMembershipAlert resource={{ ...aggregate, memberCount: 3 }} />);
    expect(screen.queryByTestId("resource-aggregate-empty")).toBeNull();
    expect(screen.queryByTestId("resource-aggregate-truncated")).toBeNull();
  });

  it("warns when the rule matches nothing", () => {
    render(<AggregateMembershipAlert resource={{ ...aggregate, memberCount: 0 }} />);
    expect(screen.getByTestId("resource-aggregate-empty")).toBeTruthy();
  });

  it("says how many matches the cap left out", () => {
    render(
      <AggregateMembershipAlert
        resource={{ ...aggregate, memberCount: 200, selectorMatchTotal: 431, selectorTruncated: true }}
      />,
    );
    const alert = screen.getByTestId("resource-aggregate-truncated");
    expect(alert.textContent).toContain("200");
    expect(alert.textContent).toContain("431");
  });
});
