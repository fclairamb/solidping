import { useState } from "react";
import { useTranslation } from "react-i18next";
import { AlertTriangle, Info } from "lucide-react";

import type { ConnectionType } from "@/api/hooks";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import {
  DEFAULT_AUDIT_STREAM_CATEGORIES,
  OPT_IN_AUDIT_STREAM_CATEGORIES,
  canStreamAudit,
  enableAuditStream,
  isAuditStreamValid,
  type AuditStreamFormValue,
} from "@/lib/audit-stream";

export interface AuditStreamPanelProps {
  /** The integration type: the panel renders nothing for a type that cannot stream. */
  type: ConnectionType;
  value: AuditStreamFormValue;
  onChange: (value: AuditStreamFormValue) => void;
  /** Whether the stream is enabled on the server: turning it off then asks first. */
  savedEnabled?: boolean;
}

const GROUPS = [
  { id: "security", categories: DEFAULT_AUDIT_STREAM_CATEGORIES },
  { id: "operations", categories: OPT_IN_AUDIT_STREAM_CATEGORIES },
] as const;

// AuditStreamPanel is the "Audit events" section of an integration form
// (spec 2026-12-16-03 §2). It takes the integration type so the OTLP and
// syslog forms reuse it unchanged. The value travels next to `settings`: it
// is the top-level `auditStream` field of the request, not a settings key.
export function AuditStreamPanel({
  type,
  value,
  onChange,
  savedEnabled = false,
}: AuditStreamPanelProps) {
  const { t } = useTranslation("integrations");
  const { t: tEvents } = useTranslation("events");
  const [confirmingOff, setConfirmingOff] = useState(false);

  if (!canStreamAudit(type)) return null;

  const selected = new Set(value.categories);

  const setEnabled = (on: boolean) => {
    if (on) {
      setConfirmingOff(false);
      onChange(enableAuditStream(value));
      return;
    }
    // Turning off a stream the server delivers asks first, in the page.
    if (savedEnabled) {
      setConfirmingOff(true);
      return;
    }
    onChange({ ...value, enabled: false });
  };

  const toggle = (category: string, on: boolean) => {
    const next = on
      ? [...value.categories, category]
      : value.categories.filter((c) => c !== category);
    onChange({ ...value, categories: next });
  };

  const setGroup = (categories: readonly string[], on: boolean) => {
    const rest = value.categories.filter((c) => !categories.includes(c));
    onChange({ ...value, categories: on ? [...rest, ...categories] : rest });
  };

  const help =
    type === "webhook"
      ? t("auditStream.panel.helpWebhook")
      : t("auditStream.panel.help");

  return (
    <div className="space-y-3 rounded border p-3" data-testid="audit-stream-panel">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <Label htmlFor="audit-stream-enabled" className="font-medium">
            {t("auditStream.panel.title")}
          </Label>
          <p className="text-xs text-muted-foreground">{help}</p>
        </div>
        <Switch
          id="audit-stream-enabled"
          data-testid="audit-stream-enabled"
          checked={value.enabled && !confirmingOff}
          onCheckedChange={setEnabled}
        />
      </div>

      {confirmingOff && (
        <Alert data-testid="audit-stream-disable-confirm">
          <AlertTriangle className="h-4 w-4" />
          <AlertDescription className="space-y-2">
            <p>{t("auditStream.panel.disableConfirm")}</p>
            <div className="flex flex-wrap gap-2">
              <Button
                type="button"
                size="sm"
                variant="destructive"
                data-testid="audit-stream-disable-confirm-yes"
                onClick={() => {
                  setConfirmingOff(false);
                  onChange({ ...value, enabled: false });
                }}
              >
                {t("auditStream.panel.disableYes")}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                data-testid="audit-stream-disable-confirm-no"
                onClick={() => setConfirmingOff(false)}
              >
                {t("auditStream.panel.disableNo")}
              </Button>
            </div>
          </AlertDescription>
        </Alert>
      )}

      {value.enabled && !confirmingOff && (
        <>
          {GROUPS.map((group) => (
            <div
              key={group.id}
              role="group"
              aria-labelledby={`audit-stream-group-${group.id}-label`}
              className="space-y-2"
              data-testid={`audit-stream-group-${group.id}`}
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span
                  id={`audit-stream-group-${group.id}-label`}
                  className="text-sm font-medium"
                >
                  {t(`auditStream.panel.groups.${group.id}`)}
                </span>
                <div className="flex gap-1">
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    className="h-7 px-2 text-xs"
                    data-testid={`audit-stream-group-${group.id}-all`}
                    onClick={() => setGroup(group.categories, true)}
                  >
                    {t("auditStream.panel.selectAll")}
                  </Button>
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    className="h-7 px-2 text-xs"
                    data-testid={`audit-stream-group-${group.id}-none`}
                    onClick={() => setGroup(group.categories, false)}
                  >
                    {t("auditStream.panel.selectNone")}
                  </Button>
                </div>
              </div>
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                {group.categories.map((category) => (
                  <label
                    key={category}
                    className="flex min-w-0 items-center gap-2 text-sm"
                  >
                    <Checkbox
                      data-testid={`audit-stream-category-${category}`}
                      checked={selected.has(category)}
                      onCheckedChange={(c) => toggle(category, c === true)}
                    />
                    <span className="truncate">
                      {tEvents(`audit.families.${category}`)}
                    </span>
                  </label>
                ))}
              </div>
            </div>
          ))}

          {!isAuditStreamValid(value) && (
            <p
              className="text-sm text-destructive"
              role="alert"
              data-testid="audit-stream-categories-error"
            >
              {t("auditStream.panel.noneSelected")}
            </p>
          )}

          <p
            className="flex items-start gap-2 text-xs text-muted-foreground"
            data-testid="audit-stream-both-note"
          >
            <Info className="mt-0.5 h-3.5 w-3.5 shrink-0" />
            <span>{t("auditStream.panel.bothNote")}</span>
          </p>
        </>
      )}
    </div>
  );
}
