import { useState } from "react";
import { useTranslation } from "react-i18next";
import { KeySquare } from "lucide-react";
import { toast } from "sonner";

import { useRotateAgentSealingKey, type AgentInfo } from "@/api/hooks";
import { rotateKeyDisabledReason } from "./agent-rotate-key-reason";
import { ApiError } from "@/api/client";
import { Button } from "@/components/ui/button";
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

/** The "Rotate key" action of an agent, with its confirmation dialog. The
 * icon variant fits the agents table, the button variant the agent page. */
export function AgentRotateKeyAction({
  org,
  agent,
  variant = "icon",
}: {
  org: string;
  agent: AgentInfo;
  variant?: "icon" | "button";
}) {
  const { t } = useTranslation(["org"]);
  const rotate = useRotateAgentSealingKey(org);
  const [open, setOpen] = useState(false);

  const reason = rotateKeyDisabledReason(agent);
  const label = t("privateLocations.rotateKey.button", "Rotate key");
  const reasonText = reason ? t(`privateLocations.rotateKey.${reason}`) : null;

  const confirm = async () => {
    try {
      await rotate.mutateAsync(agent.uid);
      toast.success(t("privateLocations.rotateKey.requested"));
    } catch (err) {
      toast.error(
        err instanceof ApiError ? err.message : t("privateLocations.rotateKey.failed"),
      );
    } finally {
      setOpen(false);
    }
  };

  return (
    <>
      {/* A disabled button gets no pointer events: the wrapper carries the
          reason as its tooltip. */}
      <span
        title={reasonText ?? label}
        data-testid={`agent-rotate-key-wrapper-${agent.uid}`}
        className={variant === "button" ? "space-y-1" : undefined}
      >
        <Button
          type="button"
          variant={variant === "icon" ? "ghost" : "outline"}
          size={variant === "icon" ? "icon" : "sm"}
          disabled={reason !== null || rotate.isPending}
          aria-label={label}
          data-testid="agent-rotate-key-button"
          data-agent-uid={agent.uid}
          data-disabled-reason={reason ?? undefined}
          onClick={() => setOpen(true)}
        >
          <KeySquare className="h-4 w-4" />
          {variant === "button" && label}
        </Button>
        {variant === "button" && reasonText && (
          <p
            className="text-xs text-muted-foreground"
            data-testid="agent-rotate-key-reason"
          >
            {reasonText}
          </p>
        )}
      </span>

      <AlertDialog open={open} onOpenChange={setOpen}>
        <AlertDialogContent data-testid="agent-rotate-key-dialog">
          <AlertDialogHeader>
            <AlertDialogTitle>{t("privateLocations.rotateKey.title")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("privateLocations.rotateKey.description")}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel data-testid="agent-rotate-key-cancel">
              {t("privateLocations.cancel", "Cancel")}
            </AlertDialogCancel>
            <AlertDialogAction onClick={confirm} data-testid="agent-rotate-key-confirm">
              {t("privateLocations.rotateKey.confirm")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
