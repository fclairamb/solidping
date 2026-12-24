import { useTranslation } from "react-i18next";
import type { UnsavedChangesBlocker } from "@/hooks/use-unsaved-changes";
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

/**
 * Confirmation shown while a form's unsaved-changes blocker (see
 * hooks/use-unsaved-changes.ts) is holding a navigation. "Stay" (the default
 * button, which also receives focus and answers Escape) resets the blocker
 * and keeps the form; "Leave" is destructive and lets the navigation through.
 */
export function LeaveConfirmDialog({ blocker }: { blocker: UnsavedChangesBlocker }) {
  const { t } = useTranslation("common");
  const blocked = blocker.status === "blocked";

  return (
    <AlertDialog open={blocked}>
      <AlertDialogContent
        data-testid="unsaved-changes-dialog"
        onEscapeKeyDown={(e) => {
          e.preventDefault();
          blocker.reset?.();
        }}
      >
        <AlertDialogHeader>
          <AlertDialogTitle>{t("unsavedChangesTitle")}</AlertDialogTitle>
          <AlertDialogDescription>
            {t("unsavedChangesBody")}
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel
            data-testid="unsaved-stay"
            onClick={() => blocker.reset?.()}
          >
            {t("unsavedChangesStay")}
          </AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            data-testid="unsaved-leave"
            onClick={() => blocker.proceed?.()}
          >
            {t("unsavedChangesLeave")}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
