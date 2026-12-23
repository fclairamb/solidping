import { useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Check, ChevronDown, Plus, X } from "lucide-react";

import { useCheckGroup, useCheckGroups, type CheckGroup } from "@/api/hooks";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { flattenGroupTree, groupAncestors } from "@/lib/check-group-tree";
import { cn } from "@/lib/utils";

export interface CheckGroupPickerProps {
  org: string;
  value?: string;
  excludeUids?: Set<string>;
  onChange: (uid: string | undefined, group?: CheckGroup) => void;
  placeholder?: string;
  disabled?: boolean;
  selectedLabel?: string;
  /** Optional data-testid for the trigger button. */
  triggerTestId?: string;
  /**
   * An extra entry listed above the groups, standing for "no group" (the bulk
   * "Move to group" takes checks out of their group with it). Picking it calls
   * `onChange(noneOption.value)`; while `value` equals it, the trigger shows
   * its label.
   */
  noneOption?: { value: string; label: string };
  /**
   * An extra entry pinned under the list that stands for "create a group", so
   * the picker is not a dead end when the org has no group or none matches the
   * search. It reads `label`, or `labelFor(search)` once the search matches no
   * group. Picking it closes the list and calls `onSelect` with the trimmed
   * search text (possibly ""): creating the group is up to the caller.
   */
  createOption?: {
    label: string;
    labelFor: (search: string) => string;
    onSelect: (search: string) => void;
  };
  /**
   * Forwarded to the Radix Popover. When the picker is rendered inside a modal
   * AlertDialog/Dialog, it must be true: otherwise the dialog's RemoveScroll
   * only shards its own content and blocks wheel events over the portaled
   * popover list, so the group list cannot be scrolled (solidping#1702).
   */
  modal?: boolean;
}

type PickerEntry =
  | { kind: "none"; label: string }
  | { kind: "group"; group: CheckGroup }
  | { kind: "create"; label: string };

/**
 * Single-select picker for a check GROUP. It deliberately mirrors CheckPicker's
 * popover + search + keyboard-navigation shape (see the design reference) so the
 * two read as one control, and labels each entry with its member count —
 * "N checks" — which is the operator-side hint that the group aggregates several
 * probes. That count is dashboard-only; it is never published on the status page.
 *
 * The group list endpoint returns every group at once (there are few of them),
 * so the search box filters client-side rather than round-tripping. Groups
 * nest (spec 2026-12-08-02): the list follows the tree, each sub-group under
 * its parent, and a sub-group reads as its path ("Platform / Payments") so two
 * groups with the same name under different parents stay apart.
 */
export function CheckGroupPicker({
  org,
  value,
  excludeUids,
  onChange,
  placeholder,
  disabled,
  selectedLabel,
  triggerTestId,
  noneOption,
  createOption,
  modal,
}: CheckGroupPickerProps) {
  const { t } = useTranslation(["statusPages", "checkGroups", "common"]);
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [activeIndex, setActiveIndex] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);

  // Self-resolved label for `value`, independent of the caller's optional
  // `selectedLabel` override. Set synchronously on select() so the trigger
  // never flashes the raw uid between picking an entity and the next render.
  const [pickedUid, setPickedUid] = useState<string | undefined>();
  const [pickedLabel, setPickedLabel] = useState<string | undefined>();

  const { data: groups = [] } = useCheckGroups(org);

  // The ancestors' names of every group, outermost first ("" for a top-level
  // group), used as the muted prefix of its row and in its search text.
  const prefixByUid = useMemo(() => {
    const out = new Map<string, string>();
    for (const g of groups) {
      out.set(
        g.uid,
        groupAncestors(groups, g.uid)
          .reverse()
          .map((a) => `${a.name} / `)
          .join(""),
      );
    }
    return out;
  }, [groups]);

  const filtered = useMemo(() => {
    const needle = query.trim().toLowerCase();
    return flattenGroupTree(groups)
      .map(({ group }) => group)
      .filter((g) => {
        if (excludeUids?.has(g.uid)) return false;
        if (!needle) return true;
        const path = `${prefixByUid.get(g.uid) ?? ""}${g.name}`;
        return path.toLowerCase().includes(needle) || g.slug.toLowerCase().includes(needle);
      });
  }, [groups, excludeUids, query, prefixByUid]);

  const pathOf = (g: CheckGroup) => `${prefixByUid.get(g.uid) ?? ""}${g.name}`;

  // What the list shows and the arrow keys walk: the "no group" entry (when
  // given and matching the search) first, then the matching groups, then the
  // "create" entry (when given), which is rendered under the scrolling list.
  const entries = useMemo<PickerEntry[]>(() => {
    const out: PickerEntry[] = [];
    const needle = query.trim().toLowerCase();
    if (noneOption && (!needle || noneOption.label.toLowerCase().includes(needle))) {
      out.push({ kind: "none", label: noneOption.label });
    }
    for (const group of filtered) out.push({ kind: "group", group });
    if (createOption) {
      const search = query.trim();
      out.push({
        kind: "create",
        label: search && filtered.length === 0 ? createOption.labelFor(search) : createOption.label,
      });
    }
    return out;
  }, [noneOption, createOption, query, filtered]);
  const createIndex = entries.findIndex((entry) => entry.kind === "create");
  const createEntry = createIndex >= 0 ? entries[createIndex] : undefined;

  // The highlighted row is clamped at render rather than reset from an effect:
  // the list can shrink under the cursor (a keystroke narrows it, or the groups
  // query refetches), and resetting in an effect would re-render a second time
  // for every keystroke. Typing also resets it directly in the change handler,
  // which is where the state actually belongs.
  const active = Math.min(activeIndex, Math.max(entries.length - 1, 0));

  // The group list endpoint returns every group at once, so a `value` set by
  // something other than this component's own select() almost always
  // resolves from `groups` already in hand; the single-group fetch only
  // fires when it genuinely doesn't (e.g. a deleted group).
  const isNone = !!noneOption && value === noneOption.value;
  const needsResolve = !selectedLabel && !isNone && !!value && value !== pickedUid;
  const fromList = needsResolve ? groups.find((g) => g.uid === value) : undefined;
  const { data: fetchedGroup, isError: fetchFailed } = useCheckGroup(org, needsResolve && !fromList ? value! : "", {});

  let triggerLabel: string;
  let isResolving = false;
  if (selectedLabel) {
    triggerLabel = selectedLabel;
  } else if (isNone) {
    triggerLabel = noneOption.label;
  } else if (!value) {
    triggerLabel = placeholder ?? t("statusPages:resources.selectGroup");
  } else if (value === pickedUid && pickedLabel) {
    triggerLabel = pickedLabel;
  } else if (fromList) {
    triggerLabel = pathOf(fromList);
  } else if (fetchedGroup) {
    triggerLabel = fetchedGroup.name;
  } else if (fetchFailed) {
    // Genuinely deleted (or otherwise inaccessible) group: fall back to the
    // uid so the field stays visible and clearable instead of crashing.
    triggerLabel = value;
  } else {
    triggerLabel = "…";
    isResolving = true;
  }

  const select = (uid: string, group?: CheckGroup) => {
    setPickedUid(uid);
    setPickedLabel(group ? pathOf(group) : uid);
    onChange(uid, group);
    setOpen(false);
    setQuery("");
  };

  const pick = (entry: PickerEntry) => {
    if (entry.kind === "group") {
      select(entry.group.uid, entry.group);
      return;
    }
    if (entry.kind === "create") {
      setOpen(false);
      setQuery("");
      createOption?.onSelect(query.trim());
      return;
    }
    if (!noneOption) return;
    setPickedUid(noneOption.value);
    setPickedLabel(noneOption.label);
    onChange(noneOption.value);
    setOpen(false);
    setQuery("");
  };

  const clear = (e: React.MouseEvent) => {
    e.stopPropagation();
    onChange(undefined);
  };

  return (
    <Popover open={open} onOpenChange={setOpen} modal={modal}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="outline"
          disabled={disabled}
          data-testid={triggerTestId}
          className={cn(
            "h-9 w-full justify-between text-left font-normal",
            (!value || isResolving) && "text-muted-foreground",
          )}
        >
          <span className="truncate">{triggerLabel}</span>
          {value ? (
            <span
              role="button"
              tabIndex={-1}
              aria-label={t("common:clear", { defaultValue: "Clear" })}
              onClick={clear}
              className="ml-2 inline-flex items-center"
            >
              <X className="h-3.5 w-3.5 opacity-60 hover:opacity-100" />
            </span>
          ) : (
            <ChevronDown className="ml-2 h-4 w-4 opacity-60" />
          )}
        </Button>
      </PopoverTrigger>
      <PopoverContent
        align="start"
        className="w-(--radix-popover-trigger-width) p-0"
        onOpenAutoFocus={(e) => {
          e.preventDefault();
          inputRef.current?.focus();
        }}
      >
        <div className="border-b p-2">
          <Input
            ref={inputRef}
            data-testid="check-group-picker-search"
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setActiveIndex(0);
            }}
            placeholder={t("statusPages:resources.searchGroups")}
            className="h-8"
            onKeyDown={(e) => {
              if (e.key === "ArrowDown") {
                e.preventDefault();
                setActiveIndex((i) => Math.min(i + 1, entries.length - 1));
              } else if (e.key === "ArrowUp") {
                e.preventDefault();
                setActiveIndex((i) => Math.max(i - 1, 0));
              } else if (e.key === "Enter" && entries[active]) {
                e.preventDefault();
                pick(entries[active]);
              } else if (e.key === "Escape") {
                e.preventDefault();
                setOpen(false);
              }
            }}
          />
        </div>
        <div className="max-h-64 overflow-y-auto p-1" data-testid="check-group-picker-list">
          {entries.every((entry) => entry.kind === "create") ? (
            <p className="px-2 py-3 text-center text-xs text-muted-foreground">
              {t("statusPages:resources.noGroupMatches")}
            </p>
          ) : (
            entries.map((entry, idx) => {
              if (entry.kind === "create") return null;
              if (entry.kind === "none") {
                return (
                  <button
                    key="__none__"
                    type="button"
                    onClick={() => pick(entry)}
                    onMouseEnter={() => setActiveIndex(idx)}
                    className={cn(
                      "flex w-full items-center gap-2 rounded-sm px-2 py-1.5 text-left text-sm italic",
                      idx === active && "bg-accent text-accent-foreground",
                    )}
                    data-testid="check-group-picker-option-none"
                  >
                    {isNone && <Check className="h-3.5 w-3.5" />}
                    <span className="truncate">{entry.label}</span>
                  </button>
                );
              }
              const g = entry.group;
              return (
                <button
                  key={g.uid}
                  type="button"
                  onClick={() => select(g.uid, g)}
                  onMouseEnter={() => setActiveIndex(idx)}
                  className={cn(
                    "flex w-full items-center justify-between gap-2 rounded-sm px-2 py-1.5 text-left text-sm",
                    idx === active && "bg-accent text-accent-foreground",
                  )}
                  data-testid={`check-group-picker-option-${g.slug}`}
                >
                  <span className="flex flex-1 items-center gap-2 truncate">
                    {value === g.uid && <Check className="h-3.5 w-3.5" />}
                    <span className="truncate">
                      {prefixByUid.get(g.uid) && (
                        <span className="text-muted-foreground">{prefixByUid.get(g.uid)}</span>
                      )}
                      <span className="font-medium">{g.name}</span>
                    </span>
                    <span className="truncate text-xs text-muted-foreground">
                      {t("statusPages:resources.groupMemberCount", {
                        count: g.checkCount,
                      })}
                    </span>
                  </span>
                </button>
              );
            })
          )}
        </div>
        {createEntry?.kind === "create" && (
          <div className="border-t p-1">
            <button
              type="button"
              onClick={() => pick(createEntry)}
              onMouseEnter={() => setActiveIndex(createIndex)}
              className={cn(
                "flex w-full items-center gap-2 rounded-sm px-2 py-1.5 text-left text-sm",
                createIndex === active && "bg-accent text-accent-foreground",
              )}
              data-testid="check-group-picker-option-create"
            >
              <Plus className="h-3.5 w-3.5 shrink-0" />
              <span className="truncate">{createEntry.label}</span>
            </button>
          </div>
        )}
      </PopoverContent>
    </Popover>
  );
}
