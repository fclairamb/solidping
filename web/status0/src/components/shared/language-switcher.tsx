import { Languages } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";

// A language is shown by its code ("EN"), never by a flag: a flag is a country,
// and a language is spoken in many (issue #1113).
const LANGUAGES = [
  { code: "en", label: "English" },
  { code: "fr", label: "Français" },
  { code: "de", label: "Deutsch" },
  { code: "es", label: "Español" },
  { code: "zh", label: "简体中文" },
] as const;

type LanguageCode = (typeof LANGUAGES)[number]["code"];

function resolveLang(lang: string | undefined): LanguageCode {
  const prefix = lang?.split("-")[0]?.toLowerCase();
  const match = LANGUAGES.find((l) => l.code === prefix);
  return match ? match.code : "en";
}

export function LanguageSwitcher() {
  const { i18n } = useTranslation();
  const currentLang = resolveLang(i18n.language);

  const switchLanguage = (code: string) => {
    i18n.changeLanguage(code);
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
            <span className="w-6 font-mono text-xs text-muted-foreground">{code.toUpperCase()}</span>
            <span>{label}</span>
            {currentLang === code && <span className="ml-auto">&#10003;</span>}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
