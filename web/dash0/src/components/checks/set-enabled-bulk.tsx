import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Loader2 } from "lucide-react";
import { toast } from "sonner";

import {
  useBulkUpdateChecks,
  useBulkUpdateChecksPreview,
  useOpenIncidentsOfChecks,
  type BulkUpdateChecksResponse,
} from "@/api/hooks";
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
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";

type Skip = BulkUpdateChecksResponse["skipped"][number];

/** How many skipped checks the toast names; the dialog lists them all. */
const TOAST_SKIPPED_MAX = 3;

/**
 * The selection bar's "Disable" and "Enable" (issue 1750), through the bulk
 * check PATCH. Opening it dry-runs the change, so the checks left untouched,
 * and why, are the server's answer. Disabling checks with open incidents
 * offers to resolve them too, like the single check does: a disabled check has
 * no jobs, so nothing else ever would.
 */
export function SetEnabledBulkDialog({
  org,
  enabled,
  checkUids,
  alreadyCount,
  open,
  onOpenChange,
  onApplied,
}: {
  org: string;
  /** What the checks become. */
  enabled: boolean;
  /** The selected checks not in that state yet. */
  checkUids: string[];
  /** How many selected checks already are, and are left out. */
  alreadyCount: number;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Called once applied, so the page can clear its selection. */
  onApplied: () => void;
}) {
  const { t } = useTranslation("checks");
  const { t: tc } = useTranslation("common");
  const [resolve, setResolve] = useState(true);
  const action = enabled ? "enable" : "disable";

  const changes = useMemo(() => ({ enabled }), [enabled]);
  const preview = useBulkUpdateChecksPreview(org, checkUids, changes, open);
  const incidents = useOpenIncidentsOfChecks(org, checkUids, open && !enabled);
  const setEnabled = useBulkUpdateChecks(org);

  const updatable = useMemo(() => (preview.data?.data ?? []).map((check) => check.uid), [preview.data]);
  const skipped = preview.data?.skipped ?? [];
  // Only of the checks that will be disabled: a skipped one keeps its incidents.
  const openIncidentCount = useMemo(() => {
    const uids = new Set(updatable);
    return (incidents.data ?? []).filter((incident) => incident.checkUid && uids.has(incident.checkUid)).length;
  }, [incidents.data, updatable]);
  // Confirming before the count is known would leave the incidents open without asking.
  const loading = preview.isLoading || incidents.isLoading;

  const skipText = (skip: Skip) => {
    const name = skip.slug || skip.uid.slice(0, 8);
    const why = skip.message || t(`bulkSelection.bulk.skip.${skip.reason}`, { defaultValue: skip.reason });
    return `${name}: ${why}`;
  };

  const handleOpenChange = (next: boolean) => {
    if (!next) {
      setResolve(true);
    }
    onOpenChange(next);
  };

  const confirm = () => {
    setEnabled.mutate(
      {
        checkUids: updatable,
        changes: openIncidentCount > 0 && resolve ? { ...changes, resolveOpenIncidents: true } : changes,
      },
      {
        onSuccess: (result) => {
          if (result.data.length > 0) {
            toast.success(t(`bulkSelection.${action}.updated`, { count: result.data.length }));
          }
          if (result.skipped.length > 0) {
            toast.error(t("bulkSelection.toggle.partial", { count: result.skipped.length }), {
              description: result.skipped.slice(0, TOAST_SKIPPED_MAX).map(skipText).join(", "),
            });
          }
          onApplied();
          handleOpenChange(false);
        },
        onError: () => {
          toast.error(t("bulkSelection.toggle.failed"));
        },
      },
    );
  };

  return (
    <AlertDialog open={open} onOpenChange={handleOpenChange}>
      <AlertDialogContent data-testid={`checks-bulk-${action}-dialog`}>
        <AlertDialogHeader>
          <AlertDialogTitle>{t(`bulkSelection.${action}.title`, { count: checkUids.length })}</AlertDialogTitle>
          <AlertDialogDescription>{t(`bulkSelection.${action}.description`)}</AlertDialogDescription>
        </AlertDialogHeader>
        <div className="space-y-2 text-sm">
          {loading ? (
            <Loader2 className="h-4 w-4 animate-spin" />
          ) : preview.isError ? (
            <p className="text-destructive" data-testid={`checks-bulk-${action}-error`}>
              {t("bulkSelection.toggle.failed")}
            </p>
          ) : (
            <>
              <p data-testid={`checks-bulk-${action}-summary`}>
                {t(`bulkSelection.${action}.willUpdate`, { count: updatable.length })}
                {alreadyCount > 0 && <> {t(`bulkSelection.${action}.already`, { count: alreadyCount })}</>}
              </p>
              {skipped.length > 0 && (
                <div data-testid={`checks-bulk-${action}-skipped`}>
                  <p>{t("bulkSelection.period.willSkip", { count: skipped.length })}</p>
                  <ul className="max-h-40 list-disc overflow-y-auto pl-5 text-muted-foreground">
                    {skipped.map((skip) => (
                      <li key={skip.uid} data-testid={`checks-bulk-${action}-skipped-item`}>
                        {skipText(skip)}
                      </li>
                    ))}
                  </ul>
                </div>
              )}
              {openIncidentCount > 0 && (
                <div className="space-y-2" data-testid="checks-bulk-disable-incidents">
                  <p>{t("bulkSelection.disable.openIncidents", { count: openIncidentCount })}</p>
                  <div className="flex items-center gap-2">
                    <Checkbox
                      id="bulk-disable-resolve-incidents"
                      checked={resolve}
                      onCheckedChange={(value) => setResolve(value === true)}
                      data-testid="checks-bulk-disable-resolve-checkbox"
                    />
                    <Label htmlFor="bulk-disable-resolve-incidents">
                      {t("detail.disableDialog.resolve", { count: openIncidentCount })}
                    </Label>
                  </div>
                </div>
              )}
            </>
          )}
        </div>
        <AlertDialogFooter>
          <AlertDialogCancel data-testid={`checks-bulk-${action}-cancel`}>{tc("cancel")}</AlertDialogCancel>
          <AlertDialogAction
            onClick={(event) => {
              event.preventDefault();
              confirm();
            }}
            disabled={setEnabled.isPending || loading || updatable.length === 0}
            data-testid={`checks-bulk-${action}-confirm`}
          >
            {setEnabled.isPending && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
            {t(`detail.${action}`)}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
