import { Languages } from "lucide-react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useAuth } from "@/contexts/AuthContext";
import { LANGUAGES, resolveLang, type LanguageCode } from "@/lib/languages";

/**
 * Menu that switches the dashboard language. Signed in, the choice is
 * also saved as the user's language, the one their emails are written in
 * (spec 2026-10-21-01); signed out it stays in this browser.
 */
export function LanguageSwitcher() {
  const { i18n, t } = useTranslation("common");
  const { changeLanguage } = useAuth();
  const currentLang = resolveLang(i18n.language);

  const pick = (code: LanguageCode) => {
    changeLanguage(code).catch(() => {
      toast.error(t("languageSaveFailed"));
    });
  };

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          className="inline-flex items-center justify-center gap-1 rounded-md px-2 text-xs font-semibold leading-none ring-offset-background transition-colors hover:bg-accent h-9"
          title={t("language")}
          aria-label={t("language")}
          data-testid="language-switcher"
        >
          <Languages className="h-4 w-4" aria-hidden="true" />
          <span data-testid="language-switcher-code">{currentLang.toUpperCase()}</span>
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {LANGUAGES.map(({ code, label }) => (
          <DropdownMenuItem
            key={code}
            onClick={() => pick(code)}
            data-testid={`language-switcher-option-${code}`}
          >
            {/* w-10 fits a regional code ("PT-BR"), not just a two-letter one. */}
            <span className="w-10 shrink-0 font-mono text-xs tracking-tight text-muted-foreground">
              {code.toUpperCase()}
            </span>
            {label}
            {currentLang === code && <span className="ml-auto">&#10003;</span>}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
