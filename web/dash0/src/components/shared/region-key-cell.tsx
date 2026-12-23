import { useState } from "react";
import { useTranslation } from "react-i18next";
import { AlertTriangle, Check as CheckIcon, ClipboardPaste, Copy, Download, KeyRound, RotateCw, X } from "lucide-react";

import { useDeleteRegionKey, useSetRegionKey, type PrivateRegion } from "@/api/hooks";
import { ApiError, type ApiErrorField } from "@/api/client";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { RewrapButton } from "@/components/shared/rewrap-button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { SecretText } from "@/components/ui/secret-text";
import { NO_CAPTURE_CLASS } from "@/lib/no-capture";
import { useSessionRecordingPaused } from "@/hooks/use-session-recording-paused";
import {
  dismissRegionKeyAdvisory,
  isRegionKeyAdvisoryDismissed,
  regionKeyPredatesFix,
} from "@/lib/region-key-advisory";
import { canSealInBrowser, generateRegionKey, isAgeRecipient, type GeneratedRegionKey } from "@/lib/sealing";
import { copyTextOrToast } from "@/lib/clipboard";

/** Error code of a region key some active agents do not report (issue #1177 part C). */
const REGION_KEY_NOT_DISTRIBUTED = "REGION_KEY_NOT_DISTRIBUTED";

/** A region key the server refused because some agents do not hold it yet. */
interface NotDistributed {
  recipient: string;
  /** The agents missing it: uid as name, agent name as message. */
  agents: ApiErrorField[];
}

/** The offline region key command (a verbatim command). */
const REGION_KEY_COMMAND = ["solidping", "agent", "region-key", "generate"].join(" ");

/** The agent environment line carrying a region key (a verbatim command). */
function agentEnvLine(identity: string): string {
  return ["SP_AGENT_REGION_KEYS", identity].join("=");
}

/**
 * The sealing key mode of a private region (spec 2026-11-08-01 §2): a key per
 * agent (default) or one shared region key. The shared key is generated in
 * the browser, shown once, and only its public recipient reaches the server.
 * The paranoid path pastes the public key of an identity generated offline
 * (`solidping agent region-key generate`, spec 2026-11-10-03 §3).
 */
export function RegionKeyCell({ org, region }: { org: string; region: PrivateRegion }) {
  const { t } = useTranslation(["org"]);
  const setKey = useSetRegionKey(org);
  const deleteKey = useDeleteRegionKey(org);
  const [generated, setGenerated] = useState<GeneratedRegionKey | null>(null);
  const [copied, setCopied] = useState(false);
  const [pasting, setPasting] = useState(false);
  // Kept once started, so its result stays on screen after the count drops.
  const [rewrapStarted, setRewrapStarted] = useState(false);
  const [pasted, setPasted] = useState("");
  const [notDistributed, setNotDistributed] = useState<NotDistributed | null>(null);
  const shared = region.keyMode === "shared" && region.regionKey;
  // The identity is on screen only while the dialog is open: replay stays
  // paused for that time (GHSA-c9qq-4m99-c7f6).
  useSessionRecordingPaused(!!generated);
  // GHSA-c9qq-4m99-c7f6: a shared key created before the fix may sit in a
  // session replay. One notice per key and browser, until dismissed.
  const keyFingerprint = region.regionKey?.fingerprint ?? "";
  const [advisoryDismissed, setAdvisoryDismissed] = useState(() =>
    keyFingerprint ? isRegionKeyAdvisoryDismissed(keyFingerprint) : true,
  );
  const showAdvisory =
    !!shared && regionKeyPredatesFix(region.regionKey?.createdAt) && !advisoryDismissed;
  const dismissAdvisory = () => {
    dismissRegionKeyAdvisory(keyFingerprint);
    setAdvisoryDismissed(true);
  };

  const generate = async () => setGenerated(await generateRegionKey());

  const copy = async () => {
    if (!generated) return;
    if (!(await copyTextOrToast(generated.identity))) return;
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  };

  const download = () => {
    if (!generated) return;
    const body = `# SolidPing region key for ${region.region}\n# public key: ${generated.recipient}\n${generated.identity}\n`;
    const url = URL.createObjectURL(new Blob([body], { type: "text/plain" }));
    const link = document.createElement("a");
    link.href = url;
    link.download = `region-key-${region.slug}.txt`;
    link.click();
    URL.revokeObjectURL(url);
  };

  // Picking `shared` generates the region key (nothing changes until it is
  // confirmed); picking `perAgent` drops it.
  const changeMode = (next: string) => {
    if (next === "shared" && !shared) void generate();
    if (next === "perAgent" && shared) deleteKey.mutate(region.slug);
  };

  // Sets the key; a key some active agents do not report holding yet comes
  // back as a 409 listing them, confirmed separately with `force`.
  const putKey = async (recipient: string): Promise<boolean> => {
    try {
      await setKey.mutateAsync({ slug: region.slug, recipient });
      return true;
    } catch (err) {
      if (err instanceof ApiError && err.code === REGION_KEY_NOT_DISTRIBUTED) {
        setNotDistributed({ recipient, agents: err.fields ?? [] });
        return true;
      }
      throw err;
    }
  };

  const confirm = async () => {
    if (!generated) return;
    if (await putKey(generated.recipient)) setGenerated(null);
  };

  const confirmPasted = async () => {
    if (!isAgeRecipient(pasted)) return;
    if (!(await putKey(pasted.trim()))) return;
    setPasting(false);
    setPasted("");
  };

  const confirmForce = async () => {
    if (!notDistributed) return;
    await setKey.mutateAsync({ slug: region.slug, recipient: notDistributed.recipient, force: true });
    setNotDistributed(null);
  };

  return (
    <div className="space-y-1" data-testid={`region-key-${region.slug}`}>
      <div className="flex flex-wrap items-center gap-1">
        <div data-testid={`region-key-mode-${region.slug}`}>
          <Select
            value={shared ? "shared" : "perAgent"}
            onValueChange={changeMode}
            disabled={setKey.isPending || deleteKey.isPending}
          >
            <SelectTrigger
              className="h-8 w-auto min-w-40"
              aria-label={t("privateLocations.regionKey.modeLabel")}
              data-testid="region-key-mode-select"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="perAgent" data-testid="region-key-mode-per-agent">
                {t("privateLocations.regionKey.perAgent")}
              </SelectItem>
              <SelectItem value="shared" disabled={!canSealInBrowser()} data-testid="region-key-mode-shared">
                {t("privateLocations.regionKey.shared")}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>
        {shared && (
          <code className="text-xs text-muted-foreground" data-testid={`region-key-fingerprint-${region.slug}`}>
            {region.regionKey?.fingerprint}
          </code>
        )}
      </div>
      {showAdvisory && (
        <div
          className="flex max-w-md items-start gap-1 rounded border border-status-warning/40 p-2 text-xs"
          data-testid={`region-key-advisory-${region.slug}`}
        >
          <AlertTriangle className="mt-0.5 h-3 w-3 shrink-0 text-status-warning" />
          <div className="min-w-0 flex-1 space-y-0.5">
            <p className="font-medium">{t("privateLocations.regionKey.advisoryTitle")}</p>
            <p className="text-muted-foreground">{t("privateLocations.regionKey.advisoryBody")}</p>
          </div>
          <Button
            variant="ghost"
            size="icon"
            className="h-5 w-5 shrink-0"
            onClick={dismissAdvisory}
            aria-label={t("privateLocations.regionKey.advisoryDismiss")}
            data-testid={`region-key-advisory-dismiss-${region.slug}`}
          >
            <X className="h-3 w-3" />
          </Button>
        </div>
      )}
      {shared && region.regionKeyClassic && (
        <div
          className="flex max-w-md items-start gap-1 text-xs text-status-warning"
          data-testid="region-key-classic-warning"
          data-region={region.slug}
        >
          <AlertTriangle className="mt-0.5 h-3 w-3 shrink-0" />
          <div className="space-y-0.5">
            <p className="font-medium">{t("privateLocations.sealingHybrid.classicWarning")}</p>
            <p className="text-muted-foreground">{t("privateLocations.sealingHybrid.classicWarningHint")}</p>
          </div>
        </div>
      )}
      {shared && (region.agentsWithRegionKey ?? 0) === 0 && (
        <p className="flex items-center gap-1 text-xs text-status-warning" data-testid={`region-key-no-agent-${region.slug}`}>
          <AlertTriangle className="h-3 w-3" />
          {t("privateLocations.regionKey.noAgent")}
        </p>
      )}
      {shared && (region.checksNeedingReseal ?? 0) > 0 && (
        <p className="text-xs text-muted-foreground" data-testid={`region-key-stale-${region.slug}`}>
          {t("privateLocations.regionKey.stale", { count: region.checksNeedingReseal })}
        </p>
      )}
      {shared && ((region.checksNeedingReseal ?? 0) > 0 || rewrapStarted) && (
        <RewrapButton
          org={org}
          region={region.region}
          testId={region.slug}
          onStarted={() => setRewrapStarted(true)}
        />
      )}
      <div className="flex flex-wrap gap-1">
        <Button
          variant="outline"
          size="sm"
          onClick={generate}
          disabled={!canSealInBrowser() || setKey.isPending}
          data-testid={shared ? "region-key-rotate-button" : "region-key-generate-button"}
        >
          {shared ? <RotateCw className="h-4 w-4" /> : <KeyRound className="h-4 w-4" />}
          {shared ? t("privateLocations.regionKey.rotate") : t("privateLocations.regionKey.generate")}
        </Button>
        <Button
          variant="outline"
          size="sm"
          onClick={() => setPasting(true)}
          disabled={setKey.isPending}
          data-testid="region-key-paste-button"
        >
          <ClipboardPaste className="h-4 w-4" />
          {t("privateLocations.regionKey.paste")}
        </Button>
      </div>
      <Dialog open={pasting} onOpenChange={(open) => !open && setPasting(false)}>
        <DialogContent data-testid="region-key-paste-dialog">
          <DialogHeader>
            <DialogTitle>{t("privateLocations.regionKey.pasteTitle", { region: region.region })}</DialogTitle>
            <DialogDescription>{t("privateLocations.regionKey.pasteDescription")}</DialogDescription>
          </DialogHeader>
          <div className="space-y-2">
            <pre className="max-w-full overflow-x-auto rounded bg-muted p-2 text-xs">
              {REGION_KEY_COMMAND}
            </pre>
            <Input
              value={pasted}
              onChange={(event) => setPasted(event.target.value)}
              placeholder="age1pq1…"
              aria-label={t("privateLocations.regionKey.pasteLabel")}
              data-testid="region-key-paste-input"
            />
            {pasted.trim() !== "" && !isAgeRecipient(pasted) && (
              <p className="text-xs text-status-error" data-testid="region-key-paste-invalid">
                {t("privateLocations.regionKey.pasteInvalid")}
              </p>
            )}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setPasting(false)} data-testid="region-key-paste-cancel">
              {t("privateLocations.regionKey.cancel")}
            </Button>
            <Button
              onClick={confirmPasted}
              disabled={!isAgeRecipient(pasted) || setKey.isPending}
              data-testid="region-key-paste-confirm"
            >
              {t("privateLocations.regionKey.pasteConfirm")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <Dialog open={!!generated} onOpenChange={(open) => !open && setGenerated(null)}>
        {/* The whole dialog is blocked from replay and autocapture, so the
            copy and download buttons record nothing either. */}
        <DialogContent className={NO_CAPTURE_CLASS} data-testid="region-key-dialog">
          <DialogHeader>
            <DialogTitle>{t("privateLocations.regionKey.dialogTitle", { region: region.region })}</DialogTitle>
            <DialogDescription>{t("privateLocations.regionKey.dialogDescription")}</DialogDescription>
          </DialogHeader>
          {generated && (
            <div className="min-w-0 space-y-3">
              <div className="flex min-w-0 items-center gap-2">
                <SecretText
                  className="min-w-0 flex-1 overflow-x-auto rounded bg-muted px-2 py-1.5 text-xs"
                  data-testid="region-key-secret"
                >
                  {generated.identity}
                </SecretText>
                <Button
                  variant="outline"
                  size="icon"
                  onClick={copy}
                  data-testid="region-key-copy"
                  aria-label={copied ? t("common:copied") : t("common:copyToClipboard")}
                >
                  {copied ? <CheckIcon className="h-4 w-4" /> : <Copy className="h-4 w-4" />}
                </Button>
                <Button
                  variant="outline"
                  size="icon"
                  onClick={download}
                  data-testid="region-key-download"
                  aria-label={t("common:download")}
                >
                  <Download className="h-4 w-4" />
                </Button>
              </div>
              <p className="text-xs text-muted-foreground">{t("privateLocations.regionKey.distribute")}</p>
              <SecretText
                as="pre"
                className="max-w-full overflow-x-auto rounded bg-muted p-2 text-xs"
                data-testid="region-key-env-line"
              >
                {agentEnvLine(generated.identity)}
              </SecretText>
            </div>
          )}
          <DialogFooter>
            <Button variant="outline" onClick={() => setGenerated(null)} data-testid="region-key-cancel">
              {t("privateLocations.regionKey.cancel")}
            </Button>
            <Button onClick={confirm} disabled={setKey.isPending} data-testid="region-key-confirm">
              {t("privateLocations.regionKey.confirm")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <Dialog open={!!notDistributed} onOpenChange={(open) => !open && setNotDistributed(null)}>
        <DialogContent data-testid="region-key-not-distributed-dialog">
          <DialogHeader>
            <DialogTitle>{t("privateLocations.sealingHybrid.notDistributedTitle")}</DialogTitle>
            <DialogDescription>{t("privateLocations.sealingHybrid.notDistributedBody")}</DialogDescription>
          </DialogHeader>
          <ul className="list-disc space-y-0.5 pl-5 text-sm" data-testid="region-key-not-distributed-list">
            {notDistributed?.agents.map((agent) => (
              <li key={agent.name} data-testid={`region-key-not-distributed-agent-${agent.name}`}>
                {agent.message}
              </li>
            ))}
          </ul>
          <DialogFooter>
            <Button
              variant="outline"
              onClick={() => setNotDistributed(null)}
              data-testid="region-key-not-distributed-cancel"
            >
              {t("privateLocations.sealingHybrid.cancel")}
            </Button>
            <Button
              variant="destructive"
              onClick={confirmForce}
              disabled={setKey.isPending}
              data-testid="region-key-force-confirm"
            >
              {t("privateLocations.sealingHybrid.forceConfirm")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
