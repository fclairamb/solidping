import { useTranslation } from "react-i18next";
import { ShieldAlert, Wand2 } from "lucide-react";
import { toast } from "sonner";

import { useSuggestAllowedHosts, useUpdateCheck, type Check } from "@/api/hooks";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { allowedHostsOf, envOf } from "@/lib/allowed-hosts";

/** A js check that expects secrets and declares no allowed hosts. */
export function needsAllowedHostsNotice(check: Check): boolean {
  if (check.type !== "js") return false;
  const config = (check.config ?? {}) as Record<string, unknown>;
  const secrets = config.secrets;
  const expectsSecrets =
    (check.configPrivateKeys ?? []).includes("secrets") ||
    (!!secrets && typeof secrets === "object" && Object.keys(secrets).length > 0);
  return expectsSecrets && allowedHostsOf(config).length === 0;
}

/**
 * "Save as template" on a js check that expects secrets and has no allowed
 * hosts (spec 2026-12-17-33): suggests setting them first, with the action
 * that fills them from the script. It does not block the save.
 */
export function AllowedHostsTemplateNotice({ org, check }: { org: string; check: Check }) {
  const { t } = useTranslation("checks");
  const suggest = useSuggestAllowedHosts(org);
  const update = useUpdateCheck(org, check.uid);
  const config = (check.config ?? {}) as Record<string, unknown>;

  const fill = async () => {
    try {
      const script = typeof config.script === "string" ? config.script : "";
      const { allowedHosts } = await suggest.mutateAsync({ script, env: envOf(config) });
      if (allowedHosts.length === 0) {
        toast.error(t("templates.allowedHostsNoneFound"));
        return;
      }
      const publicConfig = { ...config };
      delete publicConfig.secrets;
      await update.mutateAsync({ config: { ...publicConfig, allowedHosts } });
      toast.success(t("templates.allowedHostsSet", { hosts: allowedHosts.join(", ") }));
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t("templates.saveFailed"));
    }
  };

  return (
    <Alert data-testid="save-as-template-allowed-hosts-notice">
      <ShieldAlert />
      <AlertDescription className="space-y-2">
        <span className="block">{t("templates.allowedHostsNotice")}</span>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => void fill()}
          disabled={suggest.isPending || update.isPending}
          data-testid="save-as-template-allowed-hosts-fill"
        >
          <Wand2 className="h-3.5 w-3.5" />
          {t("misc.jsAllowedHostsFill")}
        </Button>
      </AlertDescription>
    </Alert>
  );
}
