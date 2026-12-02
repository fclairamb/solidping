import { useTranslation } from "react-i18next";
import { AlertTriangle, Clock } from "lucide-react";

import type { AgentInfo } from "@/api/hooks";
import { Badge } from "@/components/ui/badge";

/** The command an operator runs on an agent whose keys are read-only (a verbatim command). */
const AGENT_KEYS_ROTATE_COMMAND = ["solidping", "agent", "keys", "rotate"].join(" ");

/**
 * The post-quantum sealing key state of an agent (issue #1177 part C):
 * "Key update needed" for a classic key it cannot replace on its own, "Out
 * of sync" for an agent left without a key by its region's switch, and
 * "Waiting for the switch" for a hybrid key registered in a region still
 * sealed to classic keys. Renders nothing for an agent with nothing to say.
 */
export function AgentSealingState({ agent, testId }: { agent: AgentInfo; testId: string }) {
  const { t } = useTranslation(["org"]);

  if (agent.status !== "active") return null;

  return (
    <>
      {agent.sealingKeyUpdateNeeded && (
        <div className="space-y-0.5" data-testid={`${testId}-key-update-needed`}>
          <Badge variant="destructive" className="gap-1">
            <AlertTriangle className="h-3 w-3" />
            {t("privateLocations.sealingHybrid.keyUpdateNeeded")}
          </Badge>
          <p className="text-xs text-muted-foreground">{t("privateLocations.sealingHybrid.keyUpdateNeededHint")}</p>
          <pre className="max-w-full overflow-x-auto rounded bg-muted p-1 text-xs" data-testid={`${testId}-rotate-command`}>
            {AGENT_KEYS_ROTATE_COMMAND}
          </pre>
        </div>
      )}
      {agent.sealingOutOfSync && (
        <div className="space-y-0.5" data-testid={`${testId}-out-of-sync`}>
          <Badge variant="destructive" className="gap-1">
            <AlertTriangle className="h-3 w-3" />
            {t("privateLocations.sealingHybrid.outOfSync")}
          </Badge>
          <p className="text-xs text-muted-foreground">{t("privateLocations.sealingHybrid.outOfSyncHint")}</p>
        </div>
      )}
      {agent.nextRecipientFingerprint && (
        <div className="space-y-0.5" data-testid={`${testId}-waiting`}>
          <Badge variant="secondary" className="gap-1">
            <Clock className="h-3 w-3" />
            {t("privateLocations.sealingHybrid.waiting")}
          </Badge>
          {agent.sealingSwitchAt && (
            <p className="text-xs text-muted-foreground" data-testid={`${testId}-switch-date`}>
              {t("privateLocations.sealingHybrid.waitingHint", {
                date: new Date(agent.sealingSwitchAt).toLocaleDateString(),
              })}
            </p>
          )}
        </div>
      )}
    </>
  );
}
