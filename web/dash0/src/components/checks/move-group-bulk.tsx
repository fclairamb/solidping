import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Loader2 } from "lucide-react";
import { toast } from "sonner";

import { useBulkUpdateChecks } from "@/api/hooks";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { CheckGroupPicker } from "@/components/shared/check-group-picker";

const NO_GROUP = "none";

/**
 * The selection bar's "Move to group" (a controlled dialog): puts every
 * selected check into the chosen group, or takes them out of their group,
 * through the bulk check PATCH. `onApplied` lets the page clear its selection
 * once the move is done, so the next bulk action only covers what is ticked next.
 * The group is chosen with the searchable CheckGroupPicker, like every other
 * group field of the dashboard (solidping-business#191), "No group" first.
 */
export function MoveGroupBulkDialog({
  org,
  checkUids,
  open,
  onOpenChange,
  onApplied,
}: {
  org: string;
  checkUids: string[];
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onApplied: () => void;
}) {
  const { t } = useTranslation("checks");
  const { t: tc } = useTranslation("common");
  const [target, setTarget] = useState<string>("");
  const move = useBulkUpdateChecks(org);

  const confirm = () => {
    move.mutate(
      { checkUids, changes: { checkGroupUid: target === NO_GROUP ? "" : target } },
      {
        onSuccess: (result) => {
          toast.success(t("bulkSelection.move.moved", { count: result.data.length }));
          onApplied();
          onOpenChange(false);
        },
        onError: () => {
          toast.error(t("bulkSelection.move.failed"));
        },
      },
    );
  };

  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent data-testid="move-group-dialog">
        <AlertDialogHeader>
          <AlertDialogTitle>{t("bulkSelection.move.title", { count: checkUids.length })}</AlertDialogTitle>
          <AlertDialogDescription>{t("bulkSelection.move.pick")}</AlertDialogDescription>
        </AlertDialogHeader>
        <CheckGroupPicker
          org={org}
          value={target || undefined}
          onChange={(uid) => setTarget(uid ?? "")}
          noneOption={{ value: NO_GROUP, label: t("bulkSelection.move.none") }}
          triggerTestId="move-group-select"
          modal
        />
        <AlertDialogFooter>
          <AlertDialogCancel>{tc("cancel")}</AlertDialogCancel>
          <AlertDialogAction
            onClick={(event) => {
              event.preventDefault();
              confirm();
            }}
            disabled={move.isPending || target === ""}
            data-testid="move-group-confirm"
          >
            {move.isPending && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
            {t("bulkSelection.move.confirm")}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
