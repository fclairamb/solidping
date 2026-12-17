import { useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { FilterTrigger } from "@/components/shared/filter-trigger";
import { facetedFilterBadges, filterFacetedOptions } from "@/lib/faceted-filter";
import { Checkbox } from "@/components/ui/checkbox";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";

export interface FacetedFilterOption {
  value: string;
  label: string;
  /** Optional leading marker (e.g. a status dot) rendered before the label. */
  icon?: ReactNode;
}

export interface FacetedFilterProps {
  /** Full option list, one checkbox row per entry. */
  options: FacetedFilterOption[];
  /** Currently selected values. */
  selected: string[];
  onChange: (next: string[]) => void;
  /**
   * The dimension name shown on the trigger ("Status", "Type"). The selected
   * option labels are appended as value badges, see `facetedFilterBadges`.
   */
  title: string;
  /** data-testid on the trigger button, e.g. "status-filter". */
  testId?: string;
  /**
   * When set, the popover opens with a text input (this is its placeholder)
   * that narrows the list as you type, like the label filter's "Filter by
   * label…". Matches the label or the value, case-insensitively, as a
   * substring (see `filterFacetedOptions`). Enter toggles the first match.
   * Leave it unset for short fixed lists (status).
   */
  searchPlaceholder?: string;
}

// FacetedFilter is the checks-list multi-select popover: a trigger showing the
// dimension name and the current selection as value badges, opening a checkbox list where each
// click toggles one option. It's the answer to "pick a value, then
// optionally another" for a small, known option set (status, check type) —
// the multi-key/multi-value sibling of LabelFilter
// (components/shared/label-filter.tsx), which handles the open-ended
// key:value label case instead.
//
// The popover is left uncontrolled: Radix already keeps it open while a
// checkbox inside is toggled and closes it on an outside click or Escape, so
// several options can be ticked in one pass without extra state here.
export function FacetedFilter({
  options,
  selected,
  onChange,
  title,
  testId,
  searchPlaceholder,
}: FacetedFilterProps) {
  const { t } = useTranslation("checks");
  const { t: tCommon } = useTranslation("common");
  const [query, setQuery] = useState("");
  const visible = searchPlaceholder ? filterFacetedOptions(options, query) : options;
  const selectedSet = new Set(selected);
  const badges = facetedFilterBadges(selected, options, (count) =>
    t("filters.selected", { count }),
  );

  const toggle = (value: string) => {
    if (selectedSet.has(value)) {
      onChange(selected.filter((v) => v !== value));
    } else {
      onChange([...selected, value]);
    }
  };

  return (
    <Popover
      onOpenChange={(open) => {
        // Start each opening with the full list.
        if (!open) setQuery("");
      }}
    >
      <PopoverTrigger asChild>
        <FilterTrigger
          title={title}
          badges={badges}
          count={selected.filter((v) => options.some((o) => o.value === v)).length}
          data-testid={testId}
        />
      </PopoverTrigger>
      <PopoverContent align="start" className={searchPlaceholder ? "w-64 p-0" : "w-56 p-1"}>
        {searchPlaceholder && (
          <input
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && visible.length > 0) {
                e.preventDefault();
                toggle(visible[0].value);
              }
            }}
            placeholder={searchPlaceholder}
            aria-label={searchPlaceholder}
            className="w-full border-0 border-b border-border bg-transparent px-3 py-2.5 text-sm outline-none placeholder:text-muted-foreground"
            data-testid={testId ? `${testId}-search` : undefined}
          />
        )}
        <div
          className={`flex max-h-72 flex-col overflow-y-auto${searchPlaceholder ? " p-1" : ""}`}
        >
          {visible.length === 0 && (
            <p className="px-2 py-1.5 text-sm text-muted-foreground">
              {tCommon("labelPicker.noMatches")}
            </p>
          )}
          {visible.map((option) => {
            const checked = selectedSet.has(option.value);
            return (
              <label
                key={option.value}
                className="flex cursor-pointer items-center gap-2 rounded-sm px-2 py-1.5 text-sm hover:bg-accent hover:text-accent-foreground"
                data-testid={testId ? `${testId}-option-${option.value}` : undefined}
              >
                <Checkbox
                  checked={checked}
                  onCheckedChange={() => toggle(option.value)}
                />
                {option.icon}
                <span className="truncate">{option.label}</span>
              </label>
            );
          })}
        </div>
      </PopoverContent>
    </Popover>
  );
}
