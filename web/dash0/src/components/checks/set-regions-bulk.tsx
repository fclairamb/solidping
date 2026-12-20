import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Loader2 } from "lucide-react";
import { toast } from "sonner";

import {
  useBulkUpdateChecks,
  useBulkUpdateChecksPreview,
  useChecksMatching,
  useRegions,
  type BulkCheckFilters,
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
import { regionName } from "@/lib/region-label";

/**
 * The checks list's bulk action "Set regions…" (spec 2026-11-05-01), a
 * controlled dialog opened from the header ⋯ menu. Its scope is the checks the
 * list's filters currently match; the dialog states that count, dry-runs the
 * pin for the chosen regions, then pins them all on confirm, both through the
 * bulk check PATCH.
 */
export function SetRegionsBulkDialog({
  org,
  filters,
  checkUids,
  open,
  onOpenChange,
  onApplied,
}: {
  org: string;
  filters: BulkCheckFilters;
  /** Explicit selection: when set, it replaces the filters as the scope. */
  checkUids?: string[];
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Called once the regions are pinned, so the page can clear its selection. */
  onApplied: () => void;
}) {
  const { t } = useTranslation("checks");
  const { t: tc } = useTranslation("common");
  const [selected, setSelected] = useState<string[]>([]);

  const { data: regionsData } = useRegions(org);
  const matching = useChecksMatching(org, filters, open && !checkUids);
  const uids = useMemo(
    () => checkUids ?? (matching.data ?? []).map((check) => check.uid),
    [checkUids, matching.data],
  );
  const changes = useMemo(() => (selected.length > 0 ? { regions: selected } : null), [selected]);
  const preview = useBulkUpdateChecksPreview(org, uids, changes, open);
  const setRegions = useBulkUpdateChecks(org);

  const toggle = (slug: string) =>
    setSelected((current) =>
      current.includes(slug) ? current.filter((s) => s !== slug) : [...current, slug],
    );

  const updatable = preview.data?.data.length ?? 0;
  const skipped = preview.data?.skipped.length ?? 0;

  const confirm = () => {
    setRegions.mutate(
      { checkUids: uids, changes: { regions: selected } },
      {
        onSuccess: (result) => {
          toast.success(t("setRegions.updated", { count: result.data.length }));
          onApplied();
          onOpenChange(false);
        },
        onError: () => {
          toast.error(t("setRegions.failed"));
        },
      },
    );
  };

  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent data-testid="set-regions-dialog">
        <AlertDialogHeader>
          <AlertDialogTitle>{t("setRegions.title")}</AlertDialogTitle>
          <AlertDialogDescription data-testid="set-regions-scope">
            {matching.isLoading && !checkUids ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : uids.length > 0 ? (
              t("setRegions.scope", { count: uids.length })
            ) : (
              t("setRegions.scopeNone")
            )}
          </AlertDialogDescription>
        </AlertDialogHeader>
        {uids.length > 0 && (
          <div className="space-y-2">
            <p className="text-sm text-muted-foreground">{t("setRegions.pick")}</p>
            <div className="max-h-64 space-y-1 overflow-y-auto" data-testid="set-regions-options">
              {(regionsData?.regions ?? []).map((region) => (
                <label
                  key={region.slug}
                  className="flex cursor-pointer items-center gap-2 rounded-md border p-2 hover:bg-muted/50"
                  data-testid={`set-regions-option-${region.slug}`}
                >
                  <Checkbox
                    checked={selected.includes(region.slug)}
                    onCheckedChange={() => toggle(region.slug)}
                    data-testid={`set-regions-checkbox-${region.slug}`}
                  />
                  <span className="text-sm">
                    {region.emoji} {regionName(region)}
                  </span>
                </label>
              ))}
            </div>
            {selected.length > 0 && (
              <p className="text-sm" data-testid="set-regions-preview">
                {preview.isLoading ? (
                  <Loader2 className="h-4 w-4 animate-spin" />
                ) : (
                  <>
                    {t("setRegions.preview", { count: updatable })}
                    {skipped > 0 && <> {t("setRegions.previewSkipped", { count: skipped })}</>}
                  </>
                )}
              </p>
            )}
          </div>
        )}
        <AlertDialogFooter>
          <AlertDialogCancel>{tc("cancel")}</AlertDialogCancel>
          <AlertDialogAction
            onClick={(event) => {
              event.preventDefault();
              confirm();
            }}
            disabled={setRegions.isPending || selected.length === 0 || updatable === 0}
            data-testid="set-regions-confirm"
          >
            {setRegions.isPending && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
            {t("setRegions.confirm")}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
