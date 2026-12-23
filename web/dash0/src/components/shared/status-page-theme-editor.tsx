import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Loader2 } from "lucide-react";
import { toast } from "sonner";
import { useUpdateStatusPage, type StatusPageTheme } from "@/api/hooks";
import { ApiError } from "@/api/client";
import { Button } from "@/components/ui/button";
import { ColorField } from "@/components/ui/color-field";
import { Label } from "@/components/ui/label";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { StatusPageThemeTransfer } from "@/components/shared/status-page-theme-transfer";
import { MAX_THEME_RADIUS, normalizeTheme } from "@/lib/status-page-theme-json";
import {
  resolveTokens,
  STATUS_PAGE_THEME_PRESETS,
  THEME_TOKEN_KEYS,
  type ThemeTokenKey,
} from "@/lib/status-page-themes";

export type ThemeMode = "light" | "dark";

const DEFAULT_RADIUS = 10;

interface Props {
  org: string;
  statusPageUid: string;
  pageSlug: string;
  /** The theme currently saved on the page. */
  saved: StatusPageTheme | undefined;
  /** The edited draft; null means "untouched" (mirrors `saved`). */
  draft: StatusPageTheme | null;
  mode: ThemeMode;
  onDraftChange: (draft: StatusPageTheme | null) => void;
  onModeChange: (mode: ThemeMode) => void;
}

export function StatusPageThemeEditor({
  org,
  statusPageUid,
  pageSlug,
  saved,
  draft,
  mode,
  onDraftChange,
  onModeChange,
}: Props) {
  const { t } = useTranslation("statusPages");
  const update = useUpdateStatusPage(org, statusPageUid);
  const [busy, setBusy] = useState<"save" | "reset" | null>(null);

  const theme = draft ?? saved ?? {};
  const dirty = JSON.stringify(normalizeTheme(theme)) !== JSON.stringify(normalizeTheme(saved));
  const radius = theme.radius ?? DEFAULT_RADIUS;

  const setToken = (key: ThemeTokenKey, value: string | undefined) => {
    onDraftChange({ ...theme, [mode]: { ...theme[mode], [key]: value } });
  };

  const persist = async (next: StatusPageTheme | null, kind: "save" | "reset") => {
    setBusy(kind);
    try {
      await update.mutateAsync({ settings: { theme: next } });
      onDraftChange(null);
      toast.success(t(kind === "save" ? "appearance.theme.savedToast" : "appearance.theme.resetToast"));
    } catch (err) {
      toast.error(
        err instanceof ApiError && err.status === 422
          ? t("appearance.theme.rejected")
          : t("appearance.theme.saveFailed"),
      );
    } finally {
      setBusy(null);
    }
  };

  // What an empty field of this mode actually inherits (placeholder).
  const inherited = resolveTokens(theme, mode);
  const own = (key: ThemeTokenKey) => theme[mode]?.[key];

  return (
    <div className="space-y-4" data-testid="theme-editor">
      <div className="space-y-2">
        <Label>{t("appearance.theme.presets")}</Label>
        <div className="flex flex-wrap gap-2" data-testid="theme-presets">
          {STATUS_PAGE_THEME_PRESETS.map((preset) => {
            const colors = resolveTokens(preset.theme, mode);
            return (
              <Button
                key={preset.id}
                type="button"
                variant="outline"
                size="sm"
                // Copies the preset into the draft: no preset id is stored.
                onClick={() => onDraftChange(structuredClone(preset.theme))}
                data-testid={`theme-preset-${preset.id}`}
              >
                <span
                  className="mr-2 inline-flex h-4 w-8 overflow-hidden rounded-sm border border-border"
                  aria-hidden="true"
                >
                  <span className="flex-1" style={{ background: colors.background }} />
                  <span className="flex-1" style={{ background: colors.primary }} />
                  <span className="flex-1" style={{ background: colors.brand }} />
                </span>
                {t(`appearance.theme.presetNames.${preset.id.replace(/-(\w)/g, (_, c: string) => c.toUpperCase())}`)}
              </Button>
            );
          })}
        </div>
        <StatusPageThemeTransfer
          theme={normalizeTheme(theme)}
          pageSlug={pageSlug}
          onImport={onDraftChange}
        />
      </div>

      <Tabs value={mode} onValueChange={(value) => onModeChange(value as ThemeMode)}>
        <TabsList>
          <TabsTrigger value="light" data-testid="theme-mode-light">
            {t("appearance.theme.modeLight")}
          </TabsTrigger>
          <TabsTrigger value="dark" data-testid="theme-mode-dark">
            {t("appearance.theme.modeDark")}
          </TabsTrigger>
        </TabsList>
      </Tabs>
      {mode === "dark" && (
        <p className="text-xs text-muted-foreground" data-testid="theme-dark-note">
          {t("appearance.theme.darkNote")}
        </p>
      )}

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        {THEME_TOKEN_KEYS.map((key) => (
          <ColorField
            key={`${mode}-${key}`}
            name={`${mode}-${key}`}
            label={t(`appearance.theme.tokens.${key}`)}
            value={own(key)}
            inherited={inherited[key]}
            onChange={(value) => setToken(key, value)}
            resetLabel={t("appearance.theme.resetToken")}
            invalidLabel={t("appearance.theme.invalidColor")}
          />
        ))}
      </div>

      <div className="space-y-2">
        <Label htmlFor="theme-radius">
          {t("appearance.theme.radius", { value: radius })}
        </Label>
        <input
          id="theme-radius"
          type="range"
          min={0}
          max={MAX_THEME_RADIUS}
          step={1}
          value={radius}
          onChange={(event) => onDraftChange({ ...theme, radius: Number(event.target.value) })}
          data-testid="theme-radius"
          className="w-full accent-primary"
        />
      </div>

      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          onClick={() => persist(normalizeTheme(theme), "save")}
          disabled={!dirty || busy !== null}
          data-testid="theme-save"
        >
          {busy === "save" && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
          {t("appearance.theme.save")}
        </Button>
        <Button
          type="button"
          variant="outline"
          onClick={() => persist(null, "reset")}
          disabled={busy !== null || (saved === undefined && draft === null)}
          data-testid="theme-reset"
        >
          {t("appearance.theme.resetTheme")}
        </Button>
      </div>
    </div>
  );
}
