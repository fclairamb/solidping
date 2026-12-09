import { useMemo } from "react";

import { SelectItem } from "@/components/ui/select";
import { flattenGroupTree, type TreeGroupLike } from "@/lib/check-group-tree";

interface SelectableGroup extends TreeGroupLike {
  slug: string;
}

export interface CheckGroupSelectItemsProps<G extends SelectableGroup> {
  groups: readonly G[];
  /** Prefix of each option's data-testid, followed by the group slug. */
  testIdPrefix: string;
}

/** Extra left padding per nesting level, on top of the item's own pl-8 (2rem). */
const INDENT_REM = 1;

/**
 * The options of a plain group <Select> (check form, bulk "Move to group"),
 * laid out as the group tree (spec 2026-12-08-02, issue #1318): each sub-group
 * right under its parent, indented by its depth. The option text stays the
 * group's own name, so the closed trigger reads as before.
 */
export function CheckGroupSelectItems<G extends SelectableGroup>({
  groups,
  testIdPrefix,
}: CheckGroupSelectItemsProps<G>) {
  const entries = useMemo(() => flattenGroupTree(groups), [groups]);
  return (
    <>
      {entries.map(({ group, depth }) => (
        <SelectItem
          key={group.uid}
          value={group.uid}
          data-testid={`${testIdPrefix}${group.slug}`}
          data-depth={depth}
          style={depth > 0 ? { paddingLeft: `${2 + depth * INDENT_REM}rem` } : undefined}
        >
          {group.name}
        </SelectItem>
      ))}
    </>
  );
}
