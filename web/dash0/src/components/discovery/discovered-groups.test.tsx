/**
 * @vitest-environment jsdom
 *
 * Spec 2026-12-19-04: the grouped table shared by a scan and the suggestions
 * of a check, and the outcome of "Discover now".
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import "@/i18n";

import type { DiscoveredCheck } from "@/api/hooks";
import { GroupCard, groupChecks, isSelectable } from "./discovered-groups";
import { listingDoneMark, runOutcomeResult } from "./use-discover-now";

afterEach(cleanup);

function row(over: Partial<DiscoveredCheck>): DiscoveredCheck {
  return {
    uid: "r1",
    organizationUid: "o",
    jobUid: "",
    source: "container",
    groupKey: "thing-0001",
    groupLabel: "thing-0001",
    name: "thing-0001",
    slug: "thing-0001",
    type: "sleep",
    config: {},
    discoveredAt: "2026-12-19T00:00:00Z",
    ...over,
  };
}

function renderGroup(checks: DiscoveredCheck[], props: Partial<Parameters<typeof GroupCard>[0]> = {}) {
  const handlers = {
    onToggleCheck: vi.fn(),
    onToggleGroup: vi.fn(),
    onDismissGroup: vi.fn(),
    onDismissCheck: vi.fn(),
    onRestoreCheck: vi.fn(),
    onRelationChange: vi.fn(),
  };
  render(<GroupCard group={groupChecks(checks)[0]} selected={{}} {...handlers} {...props} />);
  return handlers;
}

describe("GroupCard", () => {
  it("offers the relation of a new row that depends on its source", () => {
    renderGroup([row({ state: "new", relation: "depends", sourceCheckUid: "s" })]);
    expect(screen.getByTestId("discovery-relation-select")).toBeTruthy();
    expect(screen.getByTestId("discovery-check-dismiss")).toBeTruthy();
  });

  it("shows the relation of a promoted row as a badge", () => {
    renderGroup([row({ state: "promoted", relation: "autonomous", promotedToCheckUid: "c" })]);
    expect(screen.queryByTestId("discovery-relation-select")).toBeNull();
    expect(screen.getByTestId("discovery-relation-badge").getAttribute("data-relation")).toBe("autonomous");
    expect(screen.getByTestId("discovery-check-promoted")).toBeTruthy();
  });

  it("shows no relation on a row found by a scan", () => {
    renderGroup([row({ state: "new" })]);
    expect(screen.queryByTestId("discovery-relation-select")).toBeNull();
    expect(screen.queryByTestId("discovery-relation-badge")).toBeNull();
  });

  it("restores a dismissed row, which cannot be selected", () => {
    const handlers = renderGroup([row({ state: "dismissed", dismissedAt: "t" })]);
    fireEvent.click(screen.getByTestId("discovery-check-restore"));
    expect(handlers.onRestoreCheck).toHaveBeenCalledTimes(1);
    expect(screen.queryByTestId("discovery-group-dismiss")).toBeNull();
    expect(screen.getByTestId("discovery-check-select").hasAttribute("disabled")).toBe(true);
  });

  it("marks a gone row", () => {
    renderGroup([row({ state: "gone", goneAt: "t", promotedToCheckUid: "c" })]);
    expect(screen.getByTestId("discovery-check-gone")).toBeTruthy();
  });
});

describe("isSelectable", () => {
  it("selects only new rows", () => {
    expect(isSelectable(row({ state: "new" }))).toBe(true);
    expect(isSelectable(row({ state: "promoted" }))).toBe(false);
    expect(isSelectable(row({ state: "dismissed" }))).toBe(false);
  });
});

describe("runOutcomeResult", () => {
  it("reads a started listing", () => {
    expect(runOutcomeResult([{ region: "a", started: false, reason: "listing_active" }, { region: "b", started: true }])).toBe("started");
  });

  it("reads a listing already running", () => {
    expect(runOutcomeResult([{ region: "a", started: false, reason: "listing_active" }])).toBe("listingActive");
  });

  it("reads a listing that could not start", () => {
    expect(runOutcomeResult([{ region: "a", started: false, reason: "no_capable_worker" }])).toBe("notStarted");
    expect(runOutcomeResult([])).toBe("notStarted");
  });
});

describe("listingDoneMark", () => {
  it("moves when a listing ends", () => {
    const before = listingDoneMark([{ region: "a", counts: {}, lastStartedAt: "1" }]);
    expect(listingDoneMark([{ region: "a", counts: {}, lastStartedAt: "2" }])).toBe(before);
    expect(listingDoneMark([{ region: "a", counts: {}, lastSucceededAt: "2" }])).not.toBe(before);
  });
});
