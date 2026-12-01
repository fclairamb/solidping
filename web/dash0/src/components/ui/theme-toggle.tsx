import { useTranslation } from "react-i18next";
import { Check, Monitor, Moon, Sun } from "lucide-react";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { type ThemeChoice, useThemeChoice } from "@/lib/theme";

const OPTIONS: { value: ThemeChoice; labelKey: string }[] = [
  { value: "light", labelKey: "themeLight" },
  { value: "dark", labelKey: "themeDark" },
  { value: "dark-gray", labelKey: "themeDarkGray" },
  { value: "system", labelKey: "themeSystem" },
];

/**
 * Theme switch: Light, Dark, Dark gray, System. Persists the choice to
 * localStorage (`theme`, plus `themeDarkVariant` for the gray variant) and
 * mirrors it onto the `html` classes, shared by the sidebar and the auth
 * screens.
 */
export function ThemeToggle({ className }: { className?: string }) {
  const { t } = useTranslation();
  const [choice, setChoice] = useThemeChoice();

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          data-testid="theme-toggle"
          className={
            className ??
            "inline-flex items-center justify-center rounded-md text-sm font-medium ring-offset-background transition-colors hover:bg-accent hover:text-accent-foreground h-9 w-9"
          }
          aria-label={t("themeSwitchLabel")}
        >
          {choice === "light" ? (
            <Sun className="h-4 w-4" />
          ) : choice === "system" ? (
            <Monitor className="h-4 w-4" />
          ) : (
            <Moon className="h-4 w-4" />
          )}
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {OPTIONS.map((option) => (
          <DropdownMenuItem
            key={option.value}
            data-testid={`theme-option-${option.value}`}
            onSelect={() => setChoice(option.value)}
          >
            <span className="flex-1">{t(option.labelKey)}</span>
            {choice === option.value && <Check className="h-4 w-4" />}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
