import { useTranslation } from "react-i18next";
import { Info, Lock, Signature } from "lucide-react";

import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import type { SealingRecipient } from "@/lib/sealing";

/** Who encrypts a check's secrets (spec 2026-11-08-01 §1). */
export type SecretEncryptionMode = "server" | "browser";

/** Why browser encryption is not offered for the current form state. */
export type BrowserSealingBlocker = "sharedRegion" | "insecureContext" | null;

interface SecretEncryptionPanelProps {
  mode: SecretEncryptionMode;
  onModeChange: (mode: SecretEncryptionMode) => void;
  /** The org requires browser sealing: the server choice is gone. */
  required: boolean;
  blocker: BrowserSealingBlocker;
  /** Recipients of the selected private regions (browser mode only). */
  recipients: SealingRecipient[];
  regions: string[];
  /** The stored secrets are browser-sealed (edit of a sealed check). */
  storedSealed: boolean;
  /** Shown once after the form switched back to server mode by itself. */
  switchedNotice: boolean;
  /** The stored blob is being replaced: every secret input is open. */
  replacing: boolean;
  onReplace: () => void;
}

/**
 * The secret encryption choice above a check's secret inputs, with the lock
 * badge of browser mode. A presentational component: the form owns the state
 * and seals on submit.
 *
 * The choice is a small signature-and-lock toggle on the right of the block,
 * next to an info tooltip that explains it: a full-width two-button choice
 * took too much room for a setting most checks never change.
 */
export function SecretEncryptionPanel({
  mode,
  onModeChange,
  required,
  blocker,
  recipients,
  regions,
  storedSealed,
  switchedNotice,
  replacing,
  onReplace,
}: SecretEncryptionPanelProps) {
  const { t } = useTranslation(["checks"]);
  const browserDisabled = blocker !== null;
  const blockerText =
    blocker === "insecureContext"
      ? t("checks:sealing.blocker.insecureContext")
      : blocker === "sharedRegion"
        ? t("checks:sealing.blocker.sharedRegion")
        : undefined;
  const regionKey = recipients.some((r) => r.kind === "region");
  const agentCount = recipients.filter((r) => r.kind === "agent").length;

  const browserOn = mode === "browser";
  // On in a required org can't be turned off; off with a blocker can't be turned on.
  const toggleDisabled = required || (!browserOn && browserDisabled);
  const modeText = browserOn ? t("checks:sealing.modeBrowser") : t("checks:sealing.modeServer");

  return (
    <div className="space-y-2" data-testid="secret-encryption-panel" data-mode={mode}>
      <div className="flex items-center justify-end gap-1">
        <Tooltip>
          <TooltipTrigger asChild>
            <button
              type="button"
              className="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              aria-label={t("checks:sealing.infoLabel")}
              data-testid="secret-encryption-info"
            >
              <Info className="h-4 w-4" />
            </button>
          </TooltipTrigger>
          <TooltipContent side="left" data-testid="secret-encryption-info-content">
            <p className="font-medium">{t("checks:sealing.label")}: {modeText}</p>
            <p className="mt-1">{t("checks:sealing.info")}</p>
            {blockerText && <p className="mt-1 text-muted-foreground">{blockerText}</p>}
          </TooltipContent>
        </Tooltip>
        <Button
          type="button"
          size="sm"
          variant={browserOn ? "default" : "outline"}
          className="h-7 gap-1 px-2"
          onClick={() => onModeChange(browserOn ? "server" : "browser")}
          disabled={toggleDisabled}
          title={blockerText ?? modeText}
          aria-label={t("checks:sealing.label")}
          aria-pressed={browserOn}
          data-testid="secret-encryption-toggle"
        >
          <Signature className="h-4 w-4" />
          <Lock className="h-4 w-4" />
        </Button>
      </div>
      {switchedNotice && (
        <Alert variant="warning" data-testid="secret-encryption-switched-notice">
          <AlertDescription>{t("checks:sealing.switchedToServer")}</AlertDescription>
        </Alert>
      )}
      {mode === "browser" && !browserDisabled && (
        <div className="space-y-1">
          {recipients.length === 0 ? (
            <Alert variant="warning" data-testid="sealed-secret-no-recipient">
              <AlertDescription>
                {t("checks:sealing.noRecipient", { regions: regions.join(", ") })}
              </AlertDescription>
            </Alert>
          ) : (
            <details data-testid="sealed-secret-recipients">
              <summary className="cursor-pointer list-none">
                <Badge variant="secondary" data-testid="sealed-secret-badge">
                  <Lock className="h-3 w-3" />
                  {regionKey
                    ? t("checks:sealing.badgeRegionKey", { regions: regions.join(", ") })
                    : t("checks:sealing.badgeAgents", { regions: regions.join(", "), count: agentCount })}
                </Badge>
              </summary>
              <ul className="mt-1 space-y-0.5 text-xs text-muted-foreground">
                {recipients.map((recipient) => (
                  <li key={recipient.fingerprint} data-testid="sealed-secret-recipient">
                    {recipient.kind === "region"
                      ? t("checks:sealing.recipientRegion", { region: recipient.region })
                      : (recipient.agentName ?? recipient.agentUid)}{" "}
                    <code>{recipient.fingerprint}</code>
                  </li>
                ))}
              </ul>
            </details>
          )}
          {storedSealed && !replacing && (
            <div className="flex flex-wrap items-center gap-2">
              <p className="text-xs text-muted-foreground" data-testid="sealed-secret-stored">
                {t("checks:sealing.stored")}
              </p>
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={onReplace}
                data-testid="sealed-secret-replace-button"
              >
                {t("checks:sealing.replace")}
              </Button>
            </div>
          )}
        </div>
      )}
    </div>
  );
}
