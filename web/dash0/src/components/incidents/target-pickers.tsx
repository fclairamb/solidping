import { useTranslation } from "react-i18next";
import { CheckPicker } from "@/components/shared/check-picker";
import { CheckGroupPicker } from "@/components/shared/check-group-picker";
import { Label } from "@/components/ui/label";

/**
 * The two pickers of a declared incident's targets: "Checks" and "Check
 * groups". Each pick is handed to the caller, which keeps the list; the
 * pickers themselves stay empty so several targets can be added in a row.
 */
export function TargetPickers({
  org,
  excludeCheckUids,
  excludeGroupUids,
  onAddCheck,
  onAddGroup,
  disabled,
  testIdPrefix,
}: {
  org: string;
  excludeCheckUids?: Set<string>;
  excludeGroupUids?: Set<string>;
  onAddCheck: (uid: string, name: string) => void;
  onAddGroup: (uid: string, name: string) => void;
  disabled?: boolean;
  testIdPrefix: string;
}) {
  const { t } = useTranslation("incidents");
  return (
    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
      <div className="space-y-1">
        <Label>{t("targets.checksLabel")}</Label>
        <CheckPicker
          org={org}
          excludeUids={excludeCheckUids}
          disabled={disabled}
          onChange={(uid, check) => {
            if (uid) onAddCheck(uid, check?.name || check?.slug || uid);
          }}
          placeholder={t("targets.addCheck")}
          triggerTestId={`${testIdPrefix}-check`}
        />
      </div>
      <div className="space-y-1">
        <Label>{t("targets.groupsLabel")}</Label>
        <CheckGroupPicker
          org={org}
          excludeUids={excludeGroupUids}
          disabled={disabled}
          onChange={(uid, group) => {
            if (uid) onAddGroup(uid, group?.name || uid);
          }}
          placeholder={t("targets.addGroup")}
          triggerTestId={`${testIdPrefix}-group`}
        />
      </div>
    </div>
  );
}
