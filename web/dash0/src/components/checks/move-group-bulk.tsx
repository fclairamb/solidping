import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Loader2 } from "lucide-react";
import { toast } from "sonner";

import { ApiError } from "@/api/client";
import { useBulkUpdateChecks, useCheckGroups, useCreateCheckGroup } from "@/api/hooks";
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
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { CheckGroupPicker } from "@/components/shared/check-group-picker";

const NO_GROUP = "none";

/**
 * The selection bar's "Move to group" (a controlled dialog): puts every
 * selected check into the chosen group, or takes them out of their group,
 * through the bulk check PATCH. `onApplied` lets the page clear its selection
 * once the move is done, so the next bulk action only covers what is ticked next.
 * The group is chosen with the searchable CheckGroupPicker, like every other
 * group field of the dashboard (solidping-business#191), "No group" first.
 *
 * The picker's "New group" entry swaps it for a name field: confirming then
 * creates the group and moves the checks into it. An org with no group starts
 * there, since it has nothing to pick (solidping-business#227).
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
  // Unset until the user (or a submit) settles it: the group list decides.
  const [mode, setMode] = useState<"pick" | "create" | undefined>();
  const [newName, setNewName] = useState("");
  const nameRef = useRef<HTMLInputElement>(null);
  const { data: groups } = useCheckGroups(org);
  const createGroup = useCreateCheckGroup(org);
  const move = useBulkUpdateChecks(org);

  const hasNoGroup = groups?.length === 0;
  const creating = mode ? mode === "create" : hasNoGroup;
  const busy = createGroup.isPending || move.isPending;
  const canConfirm = !busy && (creating ? newName.trim() !== "" : target !== "");

  const close = () => {
    setTarget("");
    setMode(undefined);
    setNewName("");
    onOpenChange(false);
  };

  const changeOpen = (next: boolean) => {
    if (next) onOpenChange(true);
    // Closing between the creation and the move would hide how it ended.
    else if (!busy) close();
  };

  const moveTo = (checkGroupUid: string, onFailed: () => void) => {
    move.mutate(
      { checkUids, changes: { checkGroupUid } },
      {
        onSuccess: (result) => {
          toast.success(t("bulkSelection.move.moved", { count: result.data.length }));
          onApplied();
          close();
        },
        onError: onFailed,
      },
    );
  };

  const createAndMove = () => {
    const name = newName.trim();
    // Pinned: the refetched list has a group before the move is over.
    setMode("create");
    createGroup.mutate(
      { name },
      {
        onSuccess: (created) => {
          moveTo(created.uid, () => {
            // The group exists now: select it, so that confirming again only
            // retries the move instead of creating a second group.
            setTarget(created.uid);
            setMode("pick");
            setNewName("");
            toast.error(t("bulkSelection.move.createdNotMoved", { name: created.name }));
          });
        },
        onError: (err) => {
          toast.error(err instanceof ApiError ? err.message : t("toast.groupCreateFailed"));
        },
      },
    );
  };

  const confirm = () => {
    if (!canConfirm) return;
    if (creating) {
      createAndMove();
    } else {
      moveTo(target === NO_GROUP ? "" : target, () => toast.error(t("bulkSelection.move.failed")));
    }
  };

  return (
    <AlertDialog open={open} onOpenChange={changeOpen}>
      <AlertDialogContent
        data-testid="move-group-dialog"
        onOpenAutoFocus={(event) => {
          // An alert dialog focuses Cancel by default.
          if (!nameRef.current) return;
          event.preventDefault();
          nameRef.current.focus();
        }}
      >
        <AlertDialogHeader>
          <AlertDialogTitle>{t("bulkSelection.move.title", { count: checkUids.length })}</AlertDialogTitle>
          <AlertDialogDescription>{creating ? t("bulkSelection.move.createHint") : t("bulkSelection.move.pick")}</AlertDialogDescription>
        </AlertDialogHeader>
        {creating ? (
          <div className="space-y-2">
            <Label htmlFor="move-group-new-name">{t("dialog.groupName")}</Label>
            <Input
              ref={nameRef}
              id="move-group-new-name"
              value={newName}
              onChange={(event) => setNewName(event.target.value)}
              onKeyDown={(event) => {
                // Enter also ends an IME composition: that one is not a submit.
                if (event.key === "Enter" && !event.nativeEvent.isComposing) {
                  event.preventDefault();
                  confirm();
                }
              }}
              placeholder={t("dialog.groupNamePlaceholder")}
              disabled={busy}
              autoFocus
              data-testid="move-group-new-name-input"
            />
            {!hasNoGroup && (
              <Button
                type="button"
                variant="link"
                className="h-auto p-0"
                disabled={busy}
                onClick={() => setMode("pick")}
                data-testid="move-group-pick-existing"
              >
                {t("bulkSelection.move.pickExisting")}
              </Button>
            )}
          </div>
        ) : (
          <CheckGroupPicker
            org={org}
            value={target || undefined}
            onChange={(uid) => setTarget(uid ?? "")}
            noneOption={{ value: NO_GROUP, label: t("bulkSelection.move.none") }}
            createOption={{
              label: t("newGroup"),
              labelFor: (name) => t("bulkSelection.move.createNamed", { name }),
              onSelect: (name) => {
                setNewName(name);
                setMode("create");
              },
            }}
            triggerTestId="move-group-select"
            modal
          />
        )}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={busy} data-testid="move-group-cancel">{tc("cancel")}</AlertDialogCancel>
          <AlertDialogAction
            onClick={(event) => {
              event.preventDefault();
              confirm();
            }}
            disabled={!canConfirm}
            data-testid="move-group-confirm"
          >
            {busy && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
            {creating ? t("bulkSelection.move.createConfirm") : t("bulkSelection.move.confirm")}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
