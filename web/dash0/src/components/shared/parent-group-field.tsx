import { useMemo } from "react";
import { useTranslation } from "react-i18next";

import { useCheckGroups } from "@/api/hooks";
import { CheckGroupPicker } from "@/components/shared/check-group-picker";
import { Label } from "@/components/ui/label";
import { allowedParents } from "@/lib/check-group-tree";

export interface ParentGroupFieldProps {
  org: string;
  /** The parent group uid, "" for the top level. */
  value: string;
  onChange: (parentUid: string) => void;
  /** The group being edited; undefined when creating a new group. */
  groupUid?: string;
  id?: string;
  /** Forwarded to the picker's Popover; true when rendered inside a modal dialog. */
  modal?: boolean;
}

/**
 * "Parent group" field of the check group forms (spec 2026-12-08-02). Empty
 * means top level. It only offers parents the server would accept: never the
 * group itself or one of its sub-groups, and never one so deep that the group
 * and its sub-groups would go past three levels.
 */
export function ParentGroupField({
  org,
  value,
  onChange,
  groupUid,
  id = "group-parent",
  modal = false,
}: ParentGroupFieldProps) {
  const { t } = useTranslation("checks");
  const { data: groups = [] } = useCheckGroups(org);

  const { excluded, noneAllowed } = useMemo(() => {
    const allowed = new Set(allowedParents(groups, groupUid).map((g) => g.uid));
    return {
      excluded: new Set(groups.filter((g) => !allowed.has(g.uid)).map((g) => g.uid)),
      noneAllowed: allowed.size === 0,
    };
  }, [groups, groupUid]);
  // A group that already holds three levels, or an org with no other group,
  // has nowhere to go: say why instead of opening an empty list.
  const locked = noneAllowed && !value;

  return (
    <div className="space-y-2">
      <Label htmlFor={id}>{t("groupForm.parent")}</Label>
      <CheckGroupPicker
        org={org}
        value={value || undefined}
        excludeUids={excluded}
        onChange={(uid) => onChange(uid ?? "")}
        placeholder={t("groupForm.parentNone")}
        disabled={locked}
        triggerTestId="group-parent-picker"
        modal={modal}
      />
      <p className="text-xs text-muted-foreground" data-testid="group-parent-help">
        {locked && groups.some((g) => g.uid !== groupUid)
          ? t("groupForm.parentNoneAllowed")
          : t("groupForm.parentHelp")}
      </p>
    </div>
  );
}
