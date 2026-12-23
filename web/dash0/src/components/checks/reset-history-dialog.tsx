import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Loader2 } from "lucide-react";
import { toast } from "sonner";
import { useResetCheckHistory, useResetCheckHistoryPreview } from "@/api/hooks";
import {
  AlertDialog,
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

const pad2 = (n: number) => String(n).padStart(2, "0");

/** A Date as an <input type="datetime-local"> value, in the browser's zone. */
function toLocalInput(date: Date): string {
  return (
    `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())}` +
    `T${pad2(date.getHours())}:${pad2(date.getMinutes())}`
  );
}

/** A datetime-local value (browser zone) as an RFC 3339 UTC date, "" if invalid. */
function localInputToIso(value: string): string {
  if (!value) return "";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "" : date.toISOString();
}

interface ResetHistoryDialogProps {
  org: string;
  checkUid: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onCloseAutoFocus?: (event: Event) => void;
}

/**
 * "Reset history" of a check (issue #1211): the admin picks a date, the dialog
 * shows the effective date (moved to the end of the aggregated bucket the date
 * falls in) and what would be deleted, from a dry run, before confirming.
 */
export function ResetHistoryDialog({
  org,
  checkUid,
  open,
  onOpenChange,
  onCloseAutoFocus,
}: ResetHistoryDialogProps) {
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      {/* Mounted only while open, so each opening starts from now: a full
          wipe is the default. */}
      {open && (
        <ResetHistoryContent
          org={org}
          checkUid={checkUid}
          onOpenChange={onOpenChange}
          onCloseAutoFocus={onCloseAutoFocus}
        />
      )}
    </AlertDialog>
  );
}

function ResetHistoryContent({
  org,
  checkUid,
  onOpenChange,
  onCloseAutoFocus,
}: Omit<ResetHistoryDialogProps, "open">) {
  const { t } = useTranslation("checks");
  const [value, setValue] = useState(() => toLocalInput(new Date()));

  const before = localInputToIso(value);
  const preview = useResetCheckHistoryPreview(org, checkUid, before, true);
  const reset = useResetCheckHistory(org, checkUid);

  const effective = preview.data
    ? new Date(preview.data.effectiveBefore)
    : null;
  const moved = preview.data
    ? new Date(preview.data.effectiveBefore).getTime() !==
      new Date(preview.data.before).getTime()
    : false;

  const handleConfirm = async () => {
    if (!before) return;
    try {
      const done = await reset.mutateAsync(before);
      toast.success(
        t("resetHistory.done", {
          date: new Date(done.effectiveBefore).toLocaleString(),
        }),
      );
      onOpenChange(false);
    } catch {
      toast.error(t("resetHistory.failed"));
    }
  };

  return (
    <AlertDialogContent
      data-testid="reset-history-dialog"
      onCloseAutoFocus={onCloseAutoFocus}
    >
      <AlertDialogHeader>
        <AlertDialogTitle data-testid="reset-history-dialog-title">
          {t("resetHistory.title")}
        </AlertDialogTitle>
        <AlertDialogDescription>
          {t("resetHistory.description")}
        </AlertDialogDescription>
      </AlertDialogHeader>

      <div className="space-y-2">
        <Label htmlFor="reset-history-before">
          {t("resetHistory.dateLabel")}
        </Label>
        <Input
          id="reset-history-before"
          type="datetime-local"
          value={value}
          max={toLocalInput(new Date())}
          onChange={(e) => setValue(e.target.value)}
          data-testid="reset-history-before-input"
        />
      </div>

      <div
        className="min-h-16 space-y-1 text-sm"
        data-testid="reset-history-preview"
      >
        {preview.isFetching && !preview.data && (
          <p
            className="flex items-center text-muted-foreground"
            data-testid="reset-history-computing"
          >
            <Loader2 className="mr-2 h-4 w-4 animate-spin" />
            {t("resetHistory.computing")}
          </p>
        )}
        {preview.isError && (
          <p
            className="text-destructive"
            data-testid="reset-history-preview-error"
          >
            {t("resetHistory.previewFailed")}
          </p>
        )}
        {preview.data && effective && (
          <>
            <p
              className="font-medium"
              data-testid="reset-history-effective-date"
            >
              {t("resetHistory.effective", {
                date: effective.toLocaleString(),
              })}
            </p>
            {moved && (
              <p
                className="text-muted-foreground"
                data-testid="reset-history-bucket-moved"
              >
                {t("resetHistory.bucketMoved")}
              </p>
            )}
            <p
              className="text-muted-foreground"
              data-testid="reset-history-counts"
            >
              {t("resetHistory.counts", {
                results: preview.data.deletedResults,
                incidents: preview.data.deletedIncidents,
                publications: preview.data.deletedPublications,
              })}
            </p>
          </>
        )}
      </div>

      <AlertDialogFooter>
        <AlertDialogCancel data-testid="reset-history-cancel">
          {t("common:cancel")}
        </AlertDialogCancel>
        <Button
          variant="destructive"
          disabled={!preview.data || preview.isFetching || reset.isPending}
          onClick={handleConfirm}
          data-testid="reset-history-confirm"
        >
          {reset.isPending ? (
            <>
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
              {t("resetHistory.resetting")}
            </>
          ) : (
            t("resetHistory.confirm")
          )}
        </Button>
      </AlertDialogFooter>
    </AlertDialogContent>
  );
}
