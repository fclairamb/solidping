/**
 * @vitest-environment jsdom
 *
 * The filter bar's URL state (spec 2026-12-18-12): the checks page and the
 * dashboard read and write the same params (q, status, type, labels, group)
 * through this hook and validator.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook } from "@testing-library/react";

import type { CheckGroup } from "@/api/hooks";
import {
  CHECKS_SEARCH_DEBOUNCE_MS,
  checksFiltersLinkSearch,
  useChecksFilters,
  validateChecksFiltersSearch,
  type ChecksFiltersSearch,
} from "./use-checks-filters";

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

const groups = [
  { uid: "g-prod", slug: "production", name: "Production", sortOrder: 2 },
  { uid: "g-stage", slug: "staging", name: "Staging", sortOrder: 1 },
] as CheckGroup[];

function setup(search: ChecksFiltersSearch, opts: { groups?: CheckGroup[]; groupsLoading?: boolean } = {}) {
  const update = vi.fn<(patch: ChecksFiltersSearch) => void>();
  const hook = renderHook(
    ({ current }: { current: ChecksFiltersSearch }) =>
      useChecksFilters({
        search: current,
        update,
        groups: "groups" in opts ? opts.groups : groups,
        groupsLoading: opts.groupsLoading ?? false,
      }),
    { initialProps: { current: search } },
  );
  return { update, hook };
}

describe("validateChecksFiltersSearch", () => {
  it("keeps the five filter params and drops bad shapes", () => {
    expect(
      validateChecksFiltersSearch({
        q: "api",
        status: "down,stale",
        type: "http",
        labels: "env:prod",
        group: "production",
        groupBy: "host",
      }),
    ).toEqual({ q: "api", status: "down,stale", type: "http", labels: "env:prod", group: "production" });

    expect(validateChecksFiltersSearch({ group: "none" }).group).toBe("none");
    expect(validateChecksFiltersSearch({ group: "Not A Slug" }).group).toBeUndefined();
    expect(validateChecksFiltersSearch({ q: "", status: 3, labels: null })).toEqual({
      q: undefined,
      status: undefined,
      type: undefined,
      labels: undefined,
      group: undefined,
    });
  });
});

describe("checksFiltersLinkSearch", () => {
  it("carries the facets and the debounced text only", () => {
    expect(
      checksFiltersLinkSearch({ q: "half-typ", status: "up", group: "production", labels: "env:prod" }, "api"),
    ).toEqual({ q: "api", status: "up", type: undefined, labels: "env:prod", group: "production" });
    expect(checksFiltersLinkSearch({}, "").q).toBeUndefined();
  });
});

describe("useChecksFilters", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it("reads the URL params", () => {
    const { hook, update } = setup({
      q: "api",
      status: "down,bogus",
      type: "http,tcp",
      labels: "env:prod,team:web",
      group: "production",
    });
    const f = hook.result.current;

    expect(f.text).toBe("api");
    expect(f.statusValues).toEqual(["down"]);
    expect(f.typeValues).toEqual(["http", "tcp"]);
    expect(f.labelFilters).toEqual({ env: "prod", team: "web" });
    expect(f.groupFilterUid).toBe("g-prod");
    expect(f.groupFilterPending).toBe(false);
    expect(f.groupFilterUnknown).toBe(false);
    expect(f.hasActiveFacets).toBe(true);
    expect(f.isFiltering).toBe(true);
    // Groups in their sort order, "Ungrouped" last.
    expect(f.groupOptions.map((o) => o.value)).toEqual(["staging", "production", "none"]);
    // Nothing to write back on mount.
    act(() => vi.advanceTimersByTime(CHECKS_SEARCH_DEBOUNCE_MS * 2));
    expect(update).not.toHaveBeenCalled();
  });

  it("writes each facet to its own param", () => {
    const { hook, update } = setup({});
    const f = hook.result.current;

    expect(f.isFiltering).toBe(false);
    f.setStatusValues(["down", "stale"]);
    f.setStatusValues([]);
    f.setTypeValues(["dns"]);
    f.setLabelFilters({ env: "prod" });
    f.setLabelFilters({});
    f.setGroupFilter("staging");
    f.resetFacets();

    expect(update.mock.calls.map(([patch]) => patch)).toEqual([
      { status: "down,stale" },
      { status: undefined },
      { type: "dns" },
      { labels: "env:prod" },
      { labels: undefined },
      { group: "staging" },
      { status: undefined, type: undefined, labels: undefined, group: undefined },
    ]);
  });

  it("writes the search text to q once debounced", () => {
    const { hook, update } = setup({});

    act(() => hook.result.current.setText("ap"));
    act(() => hook.result.current.setText("api"));
    act(() => vi.advanceTimersByTime(CHECKS_SEARCH_DEBOUNCE_MS - 1));
    expect(update).not.toHaveBeenCalled();

    act(() => vi.advanceTimersByTime(1));
    expect(update).toHaveBeenCalledTimes(1);
    expect(update).toHaveBeenCalledWith({ q: "api" });
    expect(hook.result.current.debouncedQuery).toBe("api");

    // Cleared: q leaves the URL.
    hook.rerender({ current: { q: "api" } });
    act(() => hook.result.current.setText(""));
    act(() => vi.advanceTimersByTime(CHECKS_SEARCH_DEBOUNCE_MS));
    expect(update).toHaveBeenLastCalledWith({ q: undefined });
  });

  it("holds an unresolved group back, and flags an unknown one", () => {
    const loading = setup({ group: "production" }, { groups: undefined, groupsLoading: true }).hook.result.current;
    expect(loading.groupFilterUid).toBeUndefined();
    expect(loading.groupFilterPending).toBe(true);
    expect(loading.groupFilterUnknown).toBe(false);

    const unknown = setup({ group: "nowhere" }).hook.result.current;
    expect(unknown.groupFilterPending).toBe(true);
    expect(unknown.groupFilterUnknown).toBe(true);

    const ungrouped = setup({ group: "none" }).hook.result.current;
    expect(ungrouped.groupFilterUid).toBe("none");
  });
});
