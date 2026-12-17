import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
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
 * Confirm dialog of "Resolve" on an incident that still has an open
 * publication. Coupling the two resolutions is offered, never automatic:
 * the box is on by default, and unchecking it keeps the old behaviour.
 */
export function ResolveIncidentDialog({
  open,
  pageNames,
  onCancel,
  onConfirm,
}: {
  open: boolean;
  /** Names of the status pages holding an open publication. */
  pageNames: string[];
  onCancel: () => void;
  onConfirm: (alsoResolvePublications: boolean) => void;
}) {
  const { t } = useTranslation("incidents");
  const [also, setAlso] = useState(true);

  return (
    <AlertDialog open={open} onOpenChange={(o) => !o && onCancel()}>
      <AlertDialogContent data-testid="resolve-incident-dialog">
        <AlertDialogHeader>
          <AlertDialogTitle>{t("communicate.resolve.title")}</AlertDialogTitle>
          <AlertDialogDescription>
            {t("communicate.resolve.keepsDown")}
          </AlertDialogDescription>
        </AlertDialogHeader>
        <div className="flex items-center gap-2">
          <Checkbox
            id="alsoResolvePublication"
            checked={also}
            onCheckedChange={(value) => setAlso(value === true)}
            data-testid="resolve-also-publication"
          />
          <Label htmlFor="alsoResolvePublication">
            {t("communicate.resolve.alsoPublication", {
              page: pageNames.join(", "),
            })}
          </Label>
        </div>
        <AlertDialogFooter>
          <AlertDialogCancel data-testid="resolve-incident-cancel">
            {t("publications.cancel")}
          </AlertDialogCancel>
          <AlertDialogAction
            data-testid="resolve-incident-confirm"
            onClick={() => onConfirm(also)}
          >
            {t("communicate.resolve.confirm")}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
