import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Copy, Download, Upload } from "lucide-react";
import { toast } from "sonner";
import type { StatusPageTheme } from "@/api/hooks";
import { Button } from "@/components/ui/button";
import { CodeTextarea } from "@/components/ui/code-textarea";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import { parseThemeJson, serializeTheme } from "@/lib/status-page-theme-json";
import { copyText } from "@/lib/clipboard";

const PLACEHOLDER = `{
  "radius": 12,
  "light": { "brand": "#0077b6" },
  "dark": { "background": "#08202e" }
}`;

interface Props {
  /** The theme in the editor, saved or not; null when nothing is overridden. */
  theme: StatusPageTheme | null;
  /** Names the exported file. */
  pageSlug: string;
  /** Receives a valid imported theme, as an unsaved draft. */
  onImport: (theme: StatusPageTheme) => void;
}

/** Copy, export and import of the theme being edited, as JSON. */
export function StatusPageThemeTransfer({ theme, pageSlug, onImport }: Props) {
  const { t } = useTranslation("statusPages");
  const [open, setOpen] = useState(false);
  const [text, setText] = useState("");
  const fileRef = useRef<HTMLInputElement>(null);

  const result = text.trim() === "" ? null : parseThemeJson(text);

  const handleOpenChange = (next: boolean) => {
    setOpen(next);
    if (next) setText("");
  };

  const copy = async () => {
    if (!theme) return;
    try {
      await copyText(serializeTheme(theme));
      toast.success(t("appearance.theme.transfer.copiedToast"));
    } catch {
      toast.error(t("appearance.theme.transfer.copyFailed"));
    }
  };

  const download = () => {
    if (!theme) return;
    const url = URL.createObjectURL(new Blob([serializeTheme(theme)], { type: "application/json" }));
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = `${pageSlug}-theme.json`;
    anchor.click();
    URL.revokeObjectURL(url);
  };

  const apply = () => {
    if (!result?.theme) return;
    onImport(result.theme);
    setOpen(false);
    toast.success(t("appearance.theme.transfer.importedToast"));
  };

  return (
    <div className="flex flex-wrap gap-2">
      <Button
        type="button"
        variant="ghost"
        size="sm"
        onClick={() => void copy()}
        disabled={!theme}
        data-testid="theme-copy"
      >
        <Copy className="mr-2 h-4 w-4" />
        {t("appearance.theme.transfer.copy")}
      </Button>
      <Button
        type="button"
        variant="ghost"
        size="sm"
        onClick={download}
        disabled={!theme}
        data-testid="theme-export"
      >
        <Download className="mr-2 h-4 w-4" />
        {t("appearance.theme.transfer.export")}
      </Button>
      <Button
        type="button"
        variant="ghost"
        size="sm"
        onClick={() => handleOpenChange(true)}
        data-testid="theme-import"
      >
        <Upload className="mr-2 h-4 w-4" />
        {t("appearance.theme.transfer.import")}
      </Button>

      <Dialog open={open} onOpenChange={handleOpenChange}>
        <DialogContent data-testid="theme-import-dialog">
          <DialogHeader>
            <DialogTitle>{t("appearance.theme.transfer.importTitle")}</DialogTitle>
            <DialogDescription>{t("appearance.theme.transfer.importDescription")}</DialogDescription>
          </DialogHeader>

          <div className="space-y-2">
            <div className="flex items-center justify-between gap-2">
              <Label htmlFor="theme-import-text">{t("appearance.theme.transfer.jsonLabel")}</Label>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => fileRef.current?.click()}
                data-testid="theme-import-choose-file"
              >
                {t("appearance.theme.transfer.chooseFile")}
              </Button>
              <input
                ref={fileRef}
                type="file"
                accept=".json,application/json"
                className="hidden"
                data-testid="theme-import-file"
                onChange={async (event) => {
                  const input = event.target;
                  const file = input.files?.[0];
                  if (file) setText(await file.text());
                  // Choosing the same file again must fire a change.
                  input.value = "";
                }}
              />
            </div>
            <CodeTextarea
              id="theme-import-text"
              rows={12}
              value={text}
              placeholder={PLACEHOLDER}
              onChange={(event) => setText(event.target.value)}
              aria-invalid={result?.errors ? true : undefined}
              data-testid="theme-import-text"
            />
            {result?.errors && (
              <ul
                className="max-h-32 space-y-1 overflow-y-auto text-xs text-destructive"
                role="alert"
                data-testid="theme-import-errors"
              >
                {result.errors.map(({ code, field }) => (
                  <li key={`${code}-${field ?? ""}`} className="break-words">
                    {field && <span className="font-mono">{field}: </span>}
                    {t(`appearance.theme.transfer.errors.${code}`)}
                  </li>
                ))}
              </ul>
            )}
          </div>

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => setOpen(false)}
              data-testid="theme-import-cancel"
            >
              {t("common:cancel")}
            </Button>
            <Button
              type="button"
              onClick={apply}
              disabled={!result?.theme}
              data-testid="theme-import-apply"
            >
              {t("appearance.theme.transfer.apply")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
