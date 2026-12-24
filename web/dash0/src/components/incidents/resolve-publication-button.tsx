import { useState } from "react";
import { useTranslation } from "react-i18next";
import { CheckCircle, Loader2 } from "lucide-react";
import { toast } from "sonner";
import {
  useResolveIncidentPublication,
  type IncidentPublication,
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
import { Button } from "@/components/ui/button";
import { useAuth } from "@/contexts/AuthContext";

/**
 * One click that closes a public entry whose problem is over: the server posts
 * its standard "resolved" message, in the page's language. Meant for stale
 * entries (the incident resolved, the page still announces it), where there is
 * nothing left to decide. `confirm` asks first, for an entry that may still be
 * going on: the message reaches subscribers and cannot be taken back. Renders
 * nothing for a viewer, who cannot write.
 */
export function ResolvePublicationButton({
  org,
  publication,
  pageName,
  variant = "default",
  size = "default",
  confirm = false,
}: {
  org: string;
  publication: Pick<IncidentPublication, "uid" | "statusPageUid">;
  pageName: string;
  variant?: "default" | "outline";
  size?: "default" | "sm";
  confirm?: boolean;
}) {
  const { t } = useTranslation("incidents");
  const { user } = useAuth();
  const resolve = useResolveIncidentPublication(org);
  const [confirming, setConfirming] = useState(false);

  if (user?.roles.includes("viewer")) return null;

  const doResolve = async () => {
    try {
      await resolve.mutateAsync({
        statusPageUid: publication.statusPageUid,
        uid: publication.uid,
      });
      toast.success(t("communicate.resolveOnPage.done", { page: pageName }));
    } catch {
      toast.error(t("communicate.resolveOnPage.failed", { page: pageName }));
    }
  };

  return (
    <>
      <Button
        type="button"
        variant={variant}
        size={size}
        disabled={resolve.isPending}
        title={t("communicate.resolveOnPage.hint")}
        data-testid="resolve-publication-button"
        onClick={() => (confirm ? setConfirming(true) : void doResolve())}
      >
        {resolve.isPending ? (
          <Loader2 className="h-4 w-4 animate-spin" />
        ) : (
          <CheckCircle className="h-4 w-4" />
        )}
        {t("communicate.resolveOnPage.button")}
      </Button>
      <AlertDialog open={confirming} onOpenChange={setConfirming}>
        <AlertDialogContent data-testid="resolve-publication-dialog">
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t("communicate.resolveOnPage.confirmTitle", { page: pageName })}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {t("communicate.resolveOnPage.confirmDescription")}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel data-testid="resolve-publication-cancel">
              {t("publications.cancel")}
            </AlertDialogCancel>
            <AlertDialogAction
              data-testid="resolve-publication-confirm"
              onClick={() => void doResolve()}
            >
              {t("communicate.resolve.confirm")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
