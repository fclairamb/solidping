// The suggested checks of a scan or of a source check (spec 2026-12-19-04):
// the grouped table, the selection, "Promote selected", Dismiss on a row or a
// group (with their confirmations), and Restore on a dismissed row.
import { useMemo, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { CirclePlus } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Card, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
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
import {
  useDismissCheck,
  useDismissChecks,
  useDismissGroup,
  usePromoteChecks,
  useRestoreDiscoveredCheck,
  type DiscoveredCheck,
  type DiscoveryRelation,
} from "@/api/hooks";
import {
  GroupCard,
  groupChecks,
  isSelectable,
  type CheckGroup,
} from "@/components/discovery/discovered-groups";

export interface DiscoveredChecksPanelProps {
  org: string;
  rows: DiscoveredCheck[];
  isLoading: boolean;
  /** The scan the rows come from: a group is dismissed by the scan's route. */
  jobUid?: string;
  /** Refetch after a change. */
  onChanged: () => void;
  /** What an empty list says. */
  emptyTitle: string;
  emptyDescription: string;
  /** Shown left of "Promote selected". */
  heading?: ReactNode;
}

export function DiscoveredChecksPanel({
  org,
  rows,
  isLoading,
  jobUid,
  onChanged,
  emptyTitle,
  emptyDescription,
  heading,
}: DiscoveredChecksPanelProps) {
  const { t } = useTranslation("discovery");
  const dismissCheck = useDismissCheck(org);
  const dismissGroup = useDismissGroup(org);
  const dismissChecks = useDismissChecks(org);
  const restore = useRestoreDiscoveredCheck(org);
  const promote = usePromoteChecks(org);

  const [selected, setSelected] = useState<Record<string, boolean>>({});
  const [relations, setRelations] = useState<Record<string, DiscoveryRelation>>({});
  const [pendingDismissCheck, setPendingDismissCheck] = useState<DiscoveredCheck | null>(null);
  const [pendingDismissGroup, setPendingDismissGroup] = useState<CheckGroup | null>(null);

  const groups = useMemo(() => groupChecks(rows), [rows]);
  // A row that left the list (promoted, dismissed) leaves the selection too.
  const selectedUids = useMemo(() => {
    const live = new Set(rows.filter(isSelectable).map((r) => r.uid));
    return Object.keys(selected).filter((uid) => selected[uid] && live.has(uid));
  }, [selected, rows]);
  const hasPromotable = rows.some(isSelectable);

  const toggleCheck = (uid: string) =>
    setSelected((prev) => ({ ...prev, [uid]: !prev[uid] }));

  const toggleGroup = (group: CheckGroup, checked: boolean) =>
    setSelected((prev) => {
      const next = { ...prev };
      for (const c of group.checks) {
        if (isSelectable(c)) next[c.uid] = checked;
      }
      return next;
    });

  const handlePromote = () => {
    if (selectedUids.length === 0) return;
    const autonomous: Record<string, "autonomous"> = {};
    for (const uid of selectedUids) {
      if (relations[uid] === "autonomous") autonomous[uid] = "autonomous";
    }
    promote.mutate(
      {
        uids: selectedUids,
        ...(Object.keys(autonomous).length > 0 ? { relations: autonomous } : {}),
      },
      {
        onSuccess: () => {
          toast.success(t("promoted_success"));
          setSelected({});
          onChanged();
        },
        onError: () => toast.error(t("promoted_failed")),
      },
    );
  };

  const handleDismissCheck = () => {
    if (!pendingDismissCheck) return;
    dismissCheck.mutate(pendingDismissCheck.uid, {
      onSuccess: () => {
        toast.success(t("dismissed"));
        setPendingDismissCheck(null);
        onChanged();
      },
      onError: () => toast.error(t("dismissFailed")),
    });
  };

  const handleDismissGroup = () => {
    if (!pendingDismissGroup) return;
    const done = {
      onSuccess: () => {
        toast.success(t("dismissed"));
        setPendingDismissGroup(null);
        onChanged();
      },
      onError: () => toast.error(t("dismissFailed")),
    };
    if (jobUid) {
      dismissGroup.mutate({ jobUid, group: pendingDismissGroup.key }, done);
      return;
    }
    // The rows a check found: dismiss the suggestions of the group, one by
    // one, so nothing of another source with the same group key is touched.
    dismissChecks.mutate(
      pendingDismissGroup.checks.filter(isSelectable).map((c) => c.uid),
      done,
    );
  };

  const handleRestore = (check: DiscoveredCheck) => {
    restore.mutate(check.uid, {
      onSuccess: () => {
        toast.success(t("restored"));
        onChanged();
      },
      onError: () => toast.error(t("restoreFailed")),
    });
  };

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="min-w-0">{heading}</div>
        {hasPromotable && (
          <Button
            onClick={handlePromote}
            disabled={selectedUids.length === 0 || promote.isPending}
            data-testid="discovery-promote-selected"
          >
            <CirclePlus className="mr-1 h-4 w-4" />
            {t("promoteSelected", { count: selectedUids.length })}
          </Button>
        )}
      </div>

      {isLoading ? (
        <div className="space-y-2">
          {[1, 2, 3].map((i) => (
            <Skeleton key={i} className="h-24 w-full" />
          ))}
        </div>
      ) : groups.length > 0 ? (
        <div className="space-y-3">
          {groups.map((group) => (
            <GroupCard
              key={group.key}
              group={group}
              selected={selected}
              onToggleCheck={toggleCheck}
              onToggleGroup={toggleGroup}
              onDismissGroup={setPendingDismissGroup}
              onDismissCheck={setPendingDismissCheck}
              onRestoreCheck={handleRestore}
              relations={relations}
              onRelationChange={(uid, relation) =>
                setRelations((prev) => ({ ...prev, [uid]: relation }))
              }
            />
          ))}
        </div>
      ) : (
        <Card data-testid="discovery-checks-empty">
          <CardHeader>
            <CardTitle>{emptyTitle}</CardTitle>
            <CardDescription>{emptyDescription}</CardDescription>
          </CardHeader>
        </Card>
      )}

      <AlertDialog
        open={!!pendingDismissCheck}
        onOpenChange={(open) => { if (!open) setPendingDismissCheck(null); }}
      >
        <AlertDialogContent data-testid="discovery-dismiss-dialog">
          <AlertDialogHeader>
            <AlertDialogTitle>{t("dismissConfirmTitle")}</AlertDialogTitle>
            <AlertDialogDescription>{pendingDismissCheck?.name}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel data-testid="discovery-dismiss-cancel">{t("cancel")}</AlertDialogCancel>
            <AlertDialogAction onClick={handleDismissCheck} data-testid="discovery-dismiss-confirm">
              {t("dismiss")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog
        open={!!pendingDismissGroup}
        onOpenChange={(open) => { if (!open) setPendingDismissGroup(null); }}
      >
        <AlertDialogContent data-testid="discovery-dismiss-group-dialog">
          <AlertDialogHeader>
            <AlertDialogTitle>{t("dismissGroupConfirmTitle")}</AlertDialogTitle>
            <AlertDialogDescription>{pendingDismissGroup?.label}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel data-testid="discovery-dismiss-group-cancel">{t("cancel")}</AlertDialogCancel>
            <AlertDialogAction onClick={handleDismissGroup} data-testid="discovery-dismiss-group-confirm">
              {t("dismiss")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
