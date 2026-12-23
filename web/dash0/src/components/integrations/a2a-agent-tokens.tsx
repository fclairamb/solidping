import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Copy, KeyRound, Trash2 } from "lucide-react";
import { toast } from "sonner";

import {
  useAgentTokenMutations,
  useAgentTokens,
  type CreatedAgentToken,
} from "@/api/agent-tokens";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { TimeAgo } from "@/components/ui/time-ago";
import { copyTextOrToast } from "@/lib/clipboard";

// The agent's own MCP token (spec 2026-12-11-12): an A2A integration gets a
// service-account user, so what the agent writes reads "AI agent (A2A):
// <name>" and never the name of the admin who set it up. The token is shown
// once, with the MCP URL its client is set up with.
export function AgentTokensSection({
  org,
  integrationUid,
}: {
  org: string;
  integrationUid: string;
}) {
  const { t } = useTranslation("integrations");
  const { data } = useAgentTokens(org, integrationUid);
  const { create, revoke } = useAgentTokenMutations(org, integrationUid);
  const [created, setCreated] = useState<CreatedAgentToken | null>(null);

  const handleCreate = async () => {
    try {
      setCreated(await create.mutateAsync(undefined));
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleRevoke = async (uid: string) => {
    try {
      await revoke.mutateAsync(uid);
      toast.success(t("a2a.agentTokens.revoked"));
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const copy = async (text: string) => {
    if (await copyTextOrToast(text)) toast.success(t("a2a.agentTokens.copied"));
  };

  return (
    <div
      className="space-y-3 rounded-md border p-3"
      data-testid="a2a-agent-tokens"
    >
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <Label>{t("a2a.agentTokens.title")}</Label>
          <p className="text-xs text-muted-foreground">
            {t("a2a.agentTokens.description")}
          </p>
        </div>
        <Button
          type="button"
          size="sm"
          onClick={handleCreate}
          disabled={create.isPending}
          data-testid="a2a-agent-token-create"
        >
          <KeyRound className="mr-1 h-4 w-4" />
          {t("a2a.agentTokens.create")}
        </Button>
      </div>
      {created && (
        <Alert data-testid="a2a-agent-token-created">
          <AlertTitle>{t("a2a.agentTokens.created")}</AlertTitle>
          <AlertDescription className="space-y-2">
            <div className="flex items-center gap-2">
              <Input
                readOnly
                value={created.token}
                className="font-mono text-xs"
                data-secret-input
                data-testid="a2a-agent-token-value"
              />
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => copy(created.token)}
                aria-label={t("a2a.agentTokens.copy")}
                data-testid="a2a-agent-token-copy"
              >
                <Copy className="h-4 w-4" />
              </Button>
            </div>
            <p className="text-xs">
              {t("a2a.agentTokens.mcpUrl")}:{" "}
              <code data-testid="a2a-agent-token-mcp-url">{created.mcpUrl}</code>
            </p>
          </AlertDescription>
        </Alert>
      )}
      {data && data.data.length === 0 && !created && (
        <p
          className="text-sm text-muted-foreground"
          data-testid="a2a-agent-tokens-empty"
        >
          {t("a2a.agentTokens.empty")}
        </p>
      )}
      {data && data.data.length > 0 && (
        <ul className="space-y-1">
          {data.agentName && (
            <li className="text-xs text-muted-foreground" data-testid="a2a-agent-name">
              {data.agentName}
            </li>
          )}
          {data.data.map((token) => (
            <li
              key={token.uid}
              className="flex items-center justify-between gap-2 text-sm"
              data-testid="a2a-agent-token-item"
            >
              <span>
                {token.name} · <TimeAgo date={token.createdAt} />
              </span>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => handleRevoke(token.uid)}
                aria-label={t("a2a.agentTokens.revoke")}
                data-testid="a2a-agent-token-revoke"
              >
                <Trash2 className="h-4 w-4" />
              </Button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
