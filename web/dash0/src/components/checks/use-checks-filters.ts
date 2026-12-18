import { useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import type { CheckGroup } from "@/api/hooks";
import { useDebounce } from "@/lib/use-debounce";
import { parseLabelsParam, serializeLabelsParam } from "@/lib/labels";
import {
  parseFacetedFilterParam,
  serializeFacetedFilterParam,
} from "@/lib/faceted-filter";

/**
 * The filter params of the checks list, kept in the URL by every page that
 * shows the filter bar (the checks page and the dashboard, spec
 * 2026-12-18-12). One name per param on both pages, so a filtered dashboard
 * link and a filtered checks link read the same.
 */
export interface ChecksFiltersSearch {
  /** Free-text search on the check name and slug. */
  q?: string;
  /** Comma-separated status tokens (see STATUS_FILTER_VALUES). */
  status?: string;
  /** Comma-separated check types. */
  type?: string;
  /** Label pairs, `key:value,key:value`. */
  labels?: string;
  /** A check-group slug, or "none" for ungrouped checks. */
  group?: string;
}

// Status tokens the faceted filter offers, in display order. `degraded` is
// deliberately excluded: models.CheckStatusDegraded is an aggregated/summary
// value the live pipeline never assigns to a check
// (server/internal/db/models/check.go), so it would sit in the list as a dead
// option nothing could ever match. `?status=degraded` still parses and 200s
// if a caller hand-types it — this only decides what the popover renders.
// `stale` ("No data", spec 2026-09-25-02) sits right after the failure
// states: a check nobody is measuring is the next thing an operator hunts for
// when a region goes dark.
export const STATUS_FILTER_VALUES = ["up", "down", "validating", "warning", "stale", "created", "disabled"] as const;

// Group slugs are 3-100 chars: a lowercase letter followed by 2-99 lowercase
// letters/digits/hyphens. This mirrors slugRegex in
// server/internal/handlers/checkgroups/service.go — same 3-100 rule as the
// check form's slugRegex (check-form.tsx), which validates a different
// resource.
export const groupSlugRegex = /^[a-z][a-z0-9-]{2,99}$/;

/** Search debounce of the filter bar's text box, in milliseconds. */
export const CHECKS_SEARCH_DEBOUNCE_MS = 300;

/**
 * Validates the filter params of a route's search object: unknown shapes are
 * dropped, never thrown on. Shared by the checks page and the dashboard.
 */
export function validateChecksFiltersSearch(search: Record<string, unknown>): ChecksFiltersSearch {
  return {
    labels: typeof search.labels === "string" && search.labels ? search.labels : undefined,
    status: typeof search.status === "string" && search.status ? search.status : undefined,
    type: typeof search.type === "string" && search.type ? search.type : undefined,
    q: typeof search.q === "string" && search.q ? search.q : undefined,
    group:
      typeof search.group === "string" && (search.group === "none" || groupSlugRegex.test(search.group))
        ? search.group
        : undefined,
  };
}

/**
 * The search object that carries the active filters to another page of the
 * bar (the dashboard's tiles open the checks page with them): the debounced
 * text, never the half-typed one.
 */
export function checksFiltersLinkSearch(
  search: ChecksFiltersSearch,
  debouncedQuery: string,
): ChecksFiltersSearch {
  return {
    q: debouncedQuery || undefined,
    status: search.status,
    type: search.type,
    labels: search.labels,
    group: search.group,
  };
}

export interface UseChecksFiltersArgs {
  /** The route's validated search params. */
  search: ChecksFiltersSearch;
  /** Writes a patch over the route's search params (replace, not push). */
  update: (patch: ChecksFiltersSearch) => void;
  /** The org's check groups, to resolve `group` (a slug) to the uid the API wants. */
  groups: CheckGroup[] | undefined;
  /** The groups list is still loading. */
  groupsLoading: boolean;
}

/**
 * State of the checks filter bar, the URL being the source of truth: status,
 * type, labels and group are read off the route search with no local mirror,
 * so a cold deep link renders right on first paint; the text box has local
 * state, debounced, written back to `?q=`.
 */
export function useChecksFilters({ search, update, groups, groupsLoading }: UseChecksFiltersArgs) {
  const { t } = useTranslation("checks");
  const { q: qParam, status: statusParam, type: typeParam, labels: labelsParam, group: groupParam } = search;

  // The free-text search box mirrors `?q=` in the URL so a filtered view is
  // bookmarkable/shareable and survives a reload. We seed local state from the
  // URL once on mount via a lazy initializer (the layout route otherwise races
  // a second search-validation pass that can drop the param on a cold load —
  // same pitfall/fix as discovery.new.tsx's `type` state) and write the
  // debounced value back to the URL on every change so the URL stays the
  // source of truth.
  const [text, setText] = useState(() => qParam ?? "");
  const debouncedQuery = useDebounce(text, CHECKS_SEARCH_DEBOUNCE_MS);

  // The latest writer, so the write-back effect does not re-run when the
  // caller passes a new closure on every render.
  const updateRef = useRef(update);
  useEffect(() => {
    updateRef.current = update;
  }, [update]);

  useEffect(() => {
    const next = debouncedQuery || undefined;
    // Skip the no-op write-back that would otherwise fire on every mount.
    // `navigate` is anchored to the route (`from`), so a redundant call
    // re-targets it from wherever the router has since moved — on a
    // logged-out deep link the guard has already bounced to /login, and
    // navigating back re-enters the guard with login's own search params
    // (session_expired/returnTo) folded in. That nests returnTo one level
    // deeper on every pass: an unbounded redirect loop that grows the URL
    // until the renderer hangs. Only write when the URL is actually stale.
    if (next === qParam) return;
    updateRef.current({ q: next });
  }, [debouncedQuery, qParam]);

  // Parsing is lenient (unknown status tokens are dropped rather than crashing
  // the UI); the backend still 400s a genuinely bad ?status=, and the raw
  // params are what the queries send.
  const statusValues = useMemo(
    () => parseFacetedFilterParam(statusParam, new Set<string>(STATUS_FILTER_VALUES)),
    [statusParam],
  );
  const typeValues = useMemo(() => parseFacetedFilterParam(typeParam), [typeParam]);
  const labelFilters = useMemo(() => parseLabelsParam(labelsParam), [labelsParam]);

  // ?group= is a slug (or "none"); the API wants the uid. An unknown slug
  // (once the groups list has loaded) must show an empty state, never the
  // whole list, so the queries are held back in that case.
  const groupFilterUid =
    groupParam === "none"
      ? "none"
      : groupParam
        ? (groups ?? []).find((g) => g.slug === groupParam)?.uid
        : undefined;
  const groupFilterUnknown = Boolean(groupParam) && !groupsLoading && !groupFilterUid;
  const groupFilterPending = Boolean(groupParam) && !groupFilterUid;
  const groupOptions = useMemo(
    () => [
      ...[...(groups ?? [])]
        .sort((a, b) => a.sortOrder - b.sortOrder)
        .map((g) => ({ value: g.slug, label: g.name })),
      { value: "none", label: t("filters.ungrouped") },
    ],
    [groups, t],
  );

  const setStatusValues = (next: string[]) => update({ status: serializeFacetedFilterParam(next) || undefined });
  const setTypeValues = (next: string[]) => update({ type: serializeFacetedFilterParam(next) || undefined });
  const setLabelFilters = (next: Record<string, string>) =>
    update({ labels: serializeLabelsParam(next) || undefined });
  const setGroupFilter = (slug: string | undefined) => update({ group: slug });

  // "Reset" clears the four facets (status, type, labels, group); the text
  // search is deliberately left out (spec 2026-09-30-02).
  const hasActiveFacets =
    statusValues.length > 0 || typeValues.length > 0 || Boolean(labelsParam) || Boolean(groupParam);
  const resetFacets = () => update({ status: undefined, type: undefined, labels: undefined, group: undefined });

  // Any filter narrowing the list, the debounced text included.
  const isFiltering = Boolean(debouncedQuery) || hasActiveFacets;

  return {
    text,
    setText,
    debouncedQuery,
    statusParam,
    typeParam,
    labelsParam,
    groupParam,
    statusValues,
    typeValues,
    labelFilters,
    groupFilterUid,
    groupFilterUnknown,
    groupFilterPending,
    groupOptions,
    setStatusValues,
    setTypeValues,
    setLabelFilters,
    setGroupFilter,
    hasActiveFacets,
    resetFacets,
    isFiltering,
  };
}

export type ChecksFilters = ReturnType<typeof useChecksFilters>;
