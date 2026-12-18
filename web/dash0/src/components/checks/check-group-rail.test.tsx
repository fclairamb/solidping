/**
 * @vitest-environment jsdom
 *
 * Group rail of the checks page (issue 154, step 2): counts, width clamping,
 * and the rendered tree in every locale against a one-locale i18next
 * instance, so a missing key echoes back raw and fails here.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import i18next from "i18next";
import { I18nextProvider, initReactI18next } from "react-i18next";

import checksEn from "@/locales/en/checks.json";
import checksFr from "@/locales/fr/checks.json";
import checksDe from "@/locales/de/checks.json";
import checksEs from "@/locales/es/checks.json";
import checksZh from "@/locales/zh/checks.json";
import type { CheckGroup } from "@/api/hooks";
import { CheckGroupRail } from "./check-group-rail";
import {
  RAIL_DEFAULT_WIDTH,
  RAIL_MAX_WIDTH,
  RAIL_MIN_WIDTH,
  clampRailWidth,
  railCounts,
} from "@/lib/check-group-rail";

const bundles: Record<string, Record<string, unknown>> = {
  en: checksEn,
  fr: checksFr,
  de: checksDe,
  es: checksEs,
  zh: checksZh,
};

const group = (g: Partial<CheckGroup> & Pick<CheckGroup, "uid" | "slug" | "name">): CheckGroup =>
  ({ sortOrder: 0, checkCount: 0, ...g }) as CheckGroup;

const groups: CheckGroup[] = [
  group({ uid: "p", slug: "prod", name: "Production", sortOrder: 1, checkCount: 1,
    status: "degraded", memberStatusCounts: { up: 4, down: 2 } }),
  group({ uid: "a", slug: "prod-api", name: "API", parentUid: "p", checkCount: 3,
    status: "down", memberStatusCounts: { up: 1, down: 2 } }),
  group({ uid: "s", slug: "staging", name: "Staging", sortOrder: 2, checkCount: 2 }),
  group({ uid: "s1", slug: "staging-web", name: "Web", parentUid: "s", checkCount: 5 }),
];

afterEach(() => {
  cleanup();
  window.localStorage.clear();
});

describe("railCounts", () => {
  it("uses memberStatusCounts, which already covers sub-groups", () => {
    const counts = railCounts(groups);
    expect(counts.get("p")).toEqual({ total: 6, failing: 2 });
    expect(counts.get("a")).toEqual({ total: 3, failing: 2 });
  });

  it("falls back to checkCount summed over the subtree", () => {
    const counts = railCounts(groups);
    expect(counts.get("s")).toEqual({ total: 7, failing: 0 });
    expect(counts.get("s1")).toEqual({ total: 5, failing: 0 });
  });
});

describe("clampRailWidth", () => {
  it.each([
    [100, RAIL_MIN_WIDTH],
    [9999, RAIL_MAX_WIDTH],
    [250.6, 251],
    [Number.NaN, RAIL_DEFAULT_WIDTH],
  ])("%s -> %s", (input, expected) => {
    expect(clampRailWidth(input)).toBe(expected);
  });
});

describe.each(Object.keys(bundles))("CheckGroupRail (%s)", (lng) => {
  const renderRail = (
    selected: string | undefined,
    onSelect = vi.fn(),
    counts: { allCount?: number; ungroupedCount?: number } = {},
  ) => {
    const i18n = i18next.createInstance();
    void i18n.use(initReactI18next).init({
      lng,
      fallbackLng: false,
      resources: { [lng]: { checks: bundles[lng] } },
      ns: ["checks"],
      defaultNS: "checks",
      interpolation: { escapeValue: false },
    });
    render(
      <I18nextProvider i18n={i18n}>
        <CheckGroupRail
          groups={groups}
          selected={selected}
          onSelect={onSelect}
          onHide={vi.fn()}
          {...counts}
        />
      </I18nextProvider>,
    );
    return onSelect;
  };

  // Item order: All checks, the group tree depth-first, then Ungrouped.
  const railItems = () => screen.getAllByTestId("check-group-rail-item");
  const countBadgeOf = (item: HTMLElement) =>
    item.querySelector<HTMLElement>('[data-testid="check-group-rail-total"]');

  it("renders all, the tree depth first, then no group, with no raw keys", () => {
    renderRail("prod-api");
    const items = railItems();
    expect(items.map((el) => el.getAttribute("data-group-slug"))).toEqual([
      "", "prod", "prod-api", "staging", "staging-web", "none",
    ]);
    expect(items[2].getAttribute("aria-current")).toBe("true");
    expect(document.body.textContent).not.toMatch(/groupRail\.|filters\./);
    expect(screen.getAllByTestId("check-group-rail-failing").map((el) => el.firstChild?.textContent)).toEqual(["2", "2"]);
  });

  it("counts All checks and Ungrouped once the stats are in (issue 1617)", () => {
    renderRail(undefined, undefined, { allCount: 12, ungroupedCount: 3 });
    const items = railItems();
    expect(countBadgeOf(items[0])?.textContent).toBe("12");
    expect(countBadgeOf(items[5])?.textContent).toBe("3");
    // Same style as the group counters: the localized "{{count}} checks"
    // title, never a red failing badge on the built-in entries.
    for (const item of [items[0], items[5]]) {
      expect(item.querySelector('[data-testid="check-group-rail-failing"]')).toBeNull();
      expect(countBadgeOf(item)?.getAttribute("title")).toBeTruthy();
    }
  });

  it("shows no built-in count while the stats are still loading", () => {
    renderRail(undefined);
    const items = railItems();
    expect(countBadgeOf(items[0])).toBeNull();
    expect(countBadgeOf(items[5])).toBeNull();
  });

  it("selects a group, and all checks clears the filter", () => {
    const onSelect = renderRail("prod");
    const items = screen.getAllByTestId("check-group-rail-item");
    fireEvent.click(items[3]);
    expect(onSelect).toHaveBeenLastCalledWith("staging");
    fireEvent.click(items[0]);
    expect(onSelect).toHaveBeenLastCalledWith(undefined);
  });

  it("resizes with the keyboard and keeps the width", () => {
    renderRail(undefined);
    const separator = screen.getByTestId("check-group-rail-resize");
    fireEvent.keyDown(separator, { key: "ArrowRight" });
    expect(separator.getAttribute("aria-valuenow")).toBe(String(RAIL_DEFAULT_WIDTH + 16));
    fireEvent.keyDown(separator, { key: "Home" });
    expect(separator.getAttribute("aria-valuenow")).toBe(String(RAIL_MIN_WIDTH));
    expect(window.localStorage.getItem("solidping.checks.groupRail.width")).toBe(String(RAIL_MIN_WIDTH));
  });
});
