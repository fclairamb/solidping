import { useTranslation } from "react-i18next";
import { CheckCircle, Loader2 } from "lucide-react";
import { toast } from "sonner";
import {
  useResolveIncidentPublication,
  type IncidentPublication,
} from "@/api/hooks";
import { Button } from "@/components/ui/button";
import { useAuth } from "@/contexts/AuthContext";

/**
 * One click that closes a public entry whose problem is over: the server posts
 * its standard "resolved" message, in the page's language. Meant for stale
 * entries (the incident resolved, the page still announces it), where there is
 * nothing left to decide. Renders nothing for a viewer, who cannot write.
 */
export function ResolvePublicationButton({
  org,
  publication,
  pageName,
  variant = "default",
  size = "default",
}: {
  org: string;
  publication: Pick<IncidentPublication, "uid" | "statusPageUid">;
  pageName: string;
  variant?: "default" | "outline";
  size?: "default" | "sm";
}) {
  const { t } = useTranslation("incidents");
  const { user } = useAuth();
  const resolve = useResolveIncidentPublication(org);

  if (user?.roles.includes("viewer")) return null;

  return (
    <Button
      type="button"
      variant={variant}
      size={size}
      disabled={resolve.isPending}
      title={t("communicate.resolveOnPage.hint")}
      data-testid="resolve-publication-button"
      onClick={async () => {
        try {
          await resolve.mutateAsync({
            statusPageUid: publication.statusPageUid,
            uid: publication.uid,
          });
          toast.success(t("communicate.resolveOnPage.done", { page: pageName }));
        } catch {
          toast.error(t("communicate.resolveOnPage.failed", { page: pageName }));
        }
      }}
    >
      {resolve.isPending ? (
        <Loader2 className="h-4 w-4 animate-spin" />
      ) : (
        <CheckCircle className="h-4 w-4" />
      )}
      {t("communicate.resolveOnPage.button")}
    </Button>
  );
}
