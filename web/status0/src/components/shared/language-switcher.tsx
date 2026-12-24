import { Languages } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { saveLanguage } from "@/lib/language-preference";
import { LANGUAGES, resolveLang, type LanguageCode } from "@/lib/languages";

export function LanguageSwitcher({ org, slug }: { org: string; slug: string }) {
  const { i18n } = useTranslation();
  const currentLang = resolveLang(i18n.resolvedLanguage ?? i18n.language);

  const switchLanguage = (code: LanguageCode) => {
    i18n.changeLanguage(code);
    // The only write of the visitor's pick: detected languages are not picks.
    saveLanguage(org, slug, code);
    const url = new URL(window.location.href);
    url.searchParams.set("lang", code);
    window.history.replaceState(null, "", url.toString());
  };

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          className="inline-flex items-center gap-1 text-xs font-semibold leading-none p-2 rounded transition-colors hover:bg-accent"
          title={currentLang.toUpperCase()}
          aria-label={currentLang.toUpperCase()}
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
            onClick={() => switchLanguage(code)}
            data-testid={`language-switcher-option-${code}`}
          >
            {/* w-10 fits a regional code ("PT-BR"), not just a two-letter one. */}
            <span className="w-10 shrink-0 font-mono text-xs tracking-tight text-muted-foreground">
              {code.toUpperCase()}
            </span>
            <span>{label}</span>
            {currentLang === code && <span className="ml-auto">&#10003;</span>}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
