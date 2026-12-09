import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Megaphone, X } from "lucide-react";
import { useSetUiState, useUiState } from "@/api/hooks";
import { useAcquisitionContactUrl, useDeploymentMode } from "@/api/public-config";
import { useAuth } from "@/contexts/AuthContext";
import {
  ACQUISITION_DETAILS_MAX,
  ACQUISITION_OTHER_MAX,
  ACQUISITION_SOURCES,
  ACQUISITION_UI_STATE_KEY,
  shouldShowAcquisitionPrompt,
  submitAcquisition,
  type AcquisitionSource,
  type AcquisitionUiState,
} from "@/lib/acquisition";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";

interface AcquisitionPromptProps {
  /** Checks in the current organization. */
  totalChecks: number;
  /** Told whether the card is on screen, so the star prompt never shows alongside. */
  onVisibleChange?: (visible: boolean) => void;
}

/**
 * One-time, optional "How did you hear about SolidPing?" (issue 1233), shown
 * on the dashboard home once the org has a check. Every user is asked in SaaS
 * mode, only organization admins on a self-hosted instance. The answer, or the
 * dismissal, is kept in the user-global `acquisition` ui-state entry so it is
 * never asked twice; the answer is also posted to the SolidPing contact
 * service, which emails it. Only the source, the optional texts and the email
 * are sent: never the page URL or host of the install.
 */
export function AcquisitionPrompt({ totalChecks, onVisibleChange }: AcquisitionPromptProps) {
  const contactUrl = useAcquisitionContactUrl();
  const deploymentMode = useDeploymentMode();
  const { user } = useAuth();
  const isDemo = Boolean(user?.isDemo);
  const active = Boolean(contactUrl) && !isDemo;

  const stateQuery = useUiState<AcquisitionUiState>(ACQUISITION_UI_STATE_KEY, {
    enabled: active,
  });
  const setState = useSetUiState<AcquisitionUiState>(ACQUISITION_UI_STATE_KEY);
  const [hidden, setHidden] = useState(false);

  const visible =
    !hidden &&
    shouldShowAcquisitionPrompt({
      enabled: active,
      deploymentMode,
      isDemo,
      isAdmin: Boolean(user?.isAdmin),
      totalChecks,
      uiState: stateQuery.data,
      uiStateLoaded: !stateQuery.isPending,
    });

  useEffect(() => {
    onVisibleChange?.(visible);
  }, [visible, onVisibleChange]);

  if (!visible || !contactUrl || !deploymentMode) return null;

  const at = () => new Date().toISOString();

  return (
    <AcquisitionPromptCard
      onSubmit={(source, other, details) => {
        setHidden(true);
        const trimmed = source === "other" ? other.trim().slice(0, ACQUISITION_OTHER_MAX) : "";
        setState.mutate({ source, ...(trimmed ? { other: trimmed } : {}), at: at() });
        void submitAcquisition({
          contactUrl,
          deploymentMode,
          source,
          other: trimmed,
          details,
          email: user?.email ?? "",
        });
      }}
      onDismiss={() => {
        setHidden(true);
        setState.mutate({ dismissed: true, at: at() });
      }}
    />
  );
}

export interface AcquisitionPromptCardProps {
  onSubmit?: (source: AcquisitionSource, other: string, details: string) => void;
  onDismiss?: () => void;
  /** Preselected answer, for the design reference. */
  initialSource?: AcquisitionSource;
}

/** Presentation only, so the design reference can render it with fixtures. */
export function AcquisitionPromptCard({
  onSubmit,
  onDismiss,
  initialSource,
}: AcquisitionPromptCardProps) {
  const { t } = useTranslation("dashboard");
  const [source, setSource] = useState<AcquisitionSource | undefined>(initialSource);
  const [other, setOther] = useState("");
  const [details, setDetails] = useState("");

  return (
    <Card data-testid="acquisition-prompt">
      <CardContent className="flex flex-wrap items-start gap-3 py-4">
        <Megaphone aria-hidden="true" className="mt-0.5 h-5 w-5 shrink-0 text-muted-foreground" />
        <form
          data-testid="acquisition-prompt-form"
          className="min-w-0 flex-1 space-y-3"
          onSubmit={(e) => {
            e.preventDefault();
            if (source) onSubmit?.(source, other, details);
          }}
        >
          <div className="space-y-0.5">
            <p className="text-sm font-medium" id="acquisition-prompt-title">
              {t("acquisition.title")}
            </p>
            <p className="text-sm text-muted-foreground">{t("acquisition.body")}</p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Select
              value={source}
              onValueChange={(v) => setSource(v as AcquisitionSource)}
            >
              <SelectTrigger
                className="w-full sm:w-64"
                aria-labelledby="acquisition-prompt-title"
                data-testid="acquisition-prompt-source"
              >
                <SelectValue placeholder={t("acquisition.placeholder")} />
              </SelectTrigger>
              <SelectContent>
                {ACQUISITION_SOURCES.map((s) => (
                  <SelectItem key={s} value={s} data-testid={`acquisition-source-${s}`}>
                    {t(`acquisition.sources.${s}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {source === "other" && (
              <Input
                className="w-full sm:w-64"
                value={other}
                maxLength={ACQUISITION_OTHER_MAX}
                placeholder={t("acquisition.otherPlaceholder")}
                aria-label={t("acquisition.otherPlaceholder")}
                data-testid="acquisition-prompt-other"
                onChange={(e) => setOther(e.target.value)}
              />
            )}
            <Button
              type="submit"
              size="sm"
              disabled={!source}
              data-testid="acquisition-prompt-submit"
            >
              {t("acquisition.send")}
            </Button>
          </div>
          <Textarea
            className="w-full sm:max-w-xl"
            rows={2}
            value={details}
            maxLength={ACQUISITION_DETAILS_MAX}
            placeholder={t("acquisition.detailsPlaceholder")}
            aria-label={t("acquisition.detailsPlaceholder")}
            data-testid="acquisition-prompt-details"
            onChange={(e) => setDetails(e.target.value)}
          />
          <p className="text-xs text-muted-foreground">{t("acquisition.privacy")}</p>
        </form>
        <Button
          variant="ghost"
          size="icon"
          aria-label={t("acquisition.close")}
          data-testid="acquisition-prompt-close"
          onClick={() => onDismiss?.()}
        >
          <X className="h-4 w-4" />
        </Button>
      </CardContent>
    </Card>
  );
}
