import { useTranslation } from "react-i18next";
import { Plus, Trash2 } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  headerRowErrors,
  looksLikeCredential,
  type HeaderPolicy,
  type WebhookHeaderRow,
} from "@/lib/webhook-headers";

export interface WebhookHeadersEditorProps {
  rows: WebhookHeaderRow[];
  onChange: (rows: WebhookHeaderRow[]) => void;
  /** Read-only rows: a member sees the names, never an editor. */
  disabled?: boolean;
  /** Which headers the sender owns (default: the webhook signing headers). */
  policy?: HeaderPolicy;
}

// WebhookHeadersEditor edits the request headers of a webhook: a name, a
// value and a "Secret" box per row. A stored secret header shows its name and
// a placeholder pill, never its value; typing a value replaces it. The row
// split between settings.headers and settings.secretHeaders lives in
// lib/webhook-headers.ts. Rows stack below `sm` so a phone needs no
// horizontal scroll.
export function WebhookHeadersEditor({ rows, onChange, disabled, policy = "webhook" }: WebhookHeadersEditorProps) {
  const { t } = useTranslation("integrations");
  const errors = headerRowErrors(rows, policy);

  const patch = (idx: number, next: Partial<WebhookHeaderRow>) => {
    const updated = [...rows];
    updated[idx] = { ...updated[idx], ...next };
    onChange(updated);
  };

  const rename = (idx: number, name: string) => {
    const row = rows[idx];
    // "Secret" follows the name until the value is typed, so a credential
    // pasted as "Authorization" is sealed by default.
    const secret = row.value === "" ? looksLikeCredential(name) : row.secret;
    patch(idx, { name, secret });
  };

  return (
    <div className="space-y-2" data-testid="webhook-headers">
      <div>
        <Label>{t("form.headers.title")}</Label>
        <p className="text-xs text-muted-foreground">{t("form.headers.help")}</p>
      </div>
      {rows.map((row, idx) => {
        const error = errors[idx];
        return (
          <div key={idx} className="space-y-1" data-testid={`webhook-header-row-${idx}`}>
            <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
              <Input
                type="text"
                value={row.name}
                placeholder={t("form.headers.namePlaceholder")}
                aria-label={t("form.headers.name")}
                readOnly={row.stored}
                data-secret-input
                disabled={disabled}
                onChange={(e) => rename(idx, e.target.value)}
                className="min-w-0 flex-1"
                data-testid={`webhook-header-name-${idx}`}
              />
              <div className="flex min-w-0 flex-1 items-center gap-2">
                <Input
                  type={row.secret ? "password" : "text"}
                  value={row.value}
                  placeholder={
                    row.stored
                      ? t("form.headers.storedPlaceholder")
                      : t("form.headers.valuePlaceholder")
                  }
                  aria-label={t("form.headers.value")}
                  data-secret-input
                  disabled={disabled}
                  onChange={(e) => patch(idx, { value: e.target.value })}
                  className="min-w-0 flex-1"
                  data-testid={`webhook-header-value-${idx}`}
                />
                {row.stored && row.value === "" && (
                  <Badge
                    variant="secondary"
                    className="shrink-0 font-mono tracking-widest"
                    title={t("form.headers.storedTitle")}
                    data-testid={`webhook-header-stored-${idx}`}
                  >
                    ••••
                  </Badge>
                )}
              </div>
              <div className="flex items-center justify-between gap-2 sm:justify-start">
                <label className="flex items-center gap-1.5 text-xs">
                  <Checkbox
                    checked={row.secret}
                    disabled={disabled || row.stored}
                    onCheckedChange={(c) => patch(idx, { secret: c === true })}
                    data-testid={`webhook-header-secret-${idx}`}
                  />
                  {t("form.headers.secret")}
                </label>
                {!disabled && (
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    className="shrink-0 text-destructive"
                    aria-label={t("form.headers.remove", { name: row.name || "—" })}
                    onClick={() => onChange(rows.filter((_, i) => i !== idx))}
                    data-testid={`webhook-header-remove-${idx}`}
                  >
                    <Trash2 className="h-4 w-4" />
                  </Button>
                )}
              </div>
            </div>
            {error && (
              <p
                className="text-xs text-destructive"
                role="alert"
                data-testid={`webhook-header-error-${idx}`}
              >
                {error === "signing"
                  ? t("form.headers.signingRefused", { name: row.name.trim() })
                  : error === "reserved"
                    ? t("form.headers.reservedRefused", { name: row.name.trim() })
                    : t("form.headers.duplicate", { name: row.name.trim() })}
              </p>
            )}
          </div>
        );
      })}
      {!disabled && (
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() =>
            onChange([...rows, { name: "", value: "", secret: false, stored: false }])
          }
          data-testid="webhook-header-add"
        >
          <Plus className="mr-1 h-4 w-4" />
          {t("form.headers.add")}
        </Button>
      )}
    </div>
  );
}
