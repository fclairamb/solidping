import { useMemo, type ReactNode, type Ref } from "react";
import { useTranslation } from "react-i18next";
import { Search, X } from "lucide-react";
import { useCheckTypes } from "@/api/hooks";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Kbd } from "@/components/ui/kbd";
import { FacetedFilter } from "@/components/shared/faceted-filter";
import { LabelFilter } from "@/components/shared/label-filter";
import { StatusDot } from "@/components/shared/status-dot";
import { translatedCheckTypeLabel } from "@/components/shared/check-type-identity";
import { STATUS_FILTER_VALUES, type ChecksFilters } from "@/components/checks/use-checks-filters";

export interface ChecksFilterBarProps {
  org: string;
  /** State from useChecksFilters. */
  filters: ChecksFilters;
  /** The search box, for the page's keyboard shortcuts (`/`, Esc). */
  searchInputRef?: Ref<HTMLInputElement>;
  /** Controls before the search box (the checks page's select-all). */
  leading?: ReactNode;
  /** Filters after the label filter (the checks page's scope, super admins only). */
  extraFilters?: ReactNode;
  /** View controls pushed to the right (group by, split view). */
  trailing?: ReactNode;
  /** Scope of the label suggestions besides the bar's own facets. */
  labelInternal?: string;
  /** Shows "Reset filters"; defaults to the bar's own facets being set. */
  showReset?: boolean;
  /** What "Reset filters" does; defaults to clearing the bar's facets. */
  onReset?: () => void;
  /** data-testid of the bar's container. */
  testId?: string;
}

/**
 * The filter bar of the checks list, shared by the checks page and the
 * dashboard (spec 2026-12-18-12): a debounced search box, then the status,
 * type, group and label filters and "Reset filters". Below `sm` the filters
 * scroll sideways in their own strip so the page never does (spec
 * 2026-09-30-02). The URL state lives in useChecksFilters.
 */
export function ChecksFilterBar({
  org,
  filters,
  searchInputRef,
  leading,
  extraFilters,
  trailing,
  labelInternal,
  showReset,
  onReset,
  testId,
}: ChecksFilterBarProps) {
  const { t } = useTranslation("checks");

  const statusOptions = useMemo(
    () =>
      STATUS_FILTER_VALUES.map((value) => ({
        value,
        label: t(`status.${value}`),
        // `disabled` filters on enabled=false: same grey dot as a paused row.
        icon: value === "disabled" ? <StatusDot enabled={false} /> : undefined,
      })),
    [t],
  );

  const { data: checkTypes } = useCheckTypes(org);
  const typeOptions = useMemo(
    () =>
      (checkTypes ?? [])
        .map((ct) => ({ value: ct.type, label: translatedCheckTypeLabel(t, ct.type) }))
        .sort((a, b) => a.label.localeCompare(b.label)),
    [checkTypes, t],
  );

  // The options end with "Ungrouped": more than one means the org has groups.
  const hasGroups = filters.groupOptions.length > 1;
  const resetVisible = showReset ?? filters.hasActiveFacets;

  return (
    <div className="flex flex-wrap items-center gap-2" data-testid={testId}>
      {leading}
      {/* basis-full, not w-full: flex-1's zero basis would override a width
          and squeeze the search next to the filters on a phone. */}
      <div className="relative min-w-[200px] grow basis-full sm:basis-0 sm:max-w-sm">
        <Search className="absolute left-3 top-1/2 -translate-y-1/2 h-4 w-4 text-muted-foreground" />
        <Input
          placeholder={t("searchChecks")}
          value={filters.text}
          ref={searchInputRef}
          onChange={(e) => filters.setText(e.target.value)}
          className="pl-9"
          data-testid="checks-search-input"
        />
      </div>
      {/*
        Filters left, view controls right; one 36px height throughout. Below
        sm the facet triggers scroll sideways in their own strip so the page
        never does (spec 2026-09-30-02).
      */}
      <div className="flex w-full min-w-0 flex-1 items-center gap-2 sm:contents">
        <div
          className="flex min-w-0 flex-1 items-center gap-2 overflow-x-auto sm:contents"
          data-testid="checks-filter-strip"
        >
          <FacetedFilter
            options={statusOptions}
            selected={filters.statusValues}
            onChange={filters.setStatusValues}
            title={t("filters.status")}
            testId="status-filter"
          />
          <FacetedFilter
            options={typeOptions}
            selected={filters.typeValues}
            onChange={filters.setTypeValues}
            title={t("filters.type")}
            testId="type-filter"
            searchPlaceholder={t("filters.typeSearchPlaceholder")}
          />
          {hasGroups && (
            <FacetedFilter
              options={filters.groupOptions}
              selected={filters.groupParam ? [filters.groupParam] : []}
              onChange={(next) => {
                // Single-select: keep only the option just ticked.
                const added = next.find((v) => v !== filters.groupParam);
                filters.setGroupFilter(added);
              }}
              title={t("filters.group")}
              testId="group-filter"
              searchPlaceholder={t("filters.groupSearchPlaceholder")}
            />
          )}
          <LabelFilter
            org={org}
            value={filters.labelFilters}
            selection={{
              status: filters.statusParam,
              type: filters.typeParam,
              checkGroupUid: filters.groupFilterUid,
              internal: labelInternal,
              checkQuery: filters.debouncedQuery || undefined,
            }}
            onChange={filters.setLabelFilters}
          />
          {extraFilters}
          {resetVisible && (
            <Button
              variant="ghost"
              onClick={onReset ?? filters.resetFacets}
              className="shrink-0"
              data-testid="reset-filters"
            >
              {t("resetFilters")}
              <X className="h-4 w-4" />
              <Kbd className="ml-1 hidden md:inline-flex">{t("common:shortcuts.esc")}</Kbd>
            </Button>
          )}
        </div>
        {trailing}
      </div>
    </div>
  );
}
