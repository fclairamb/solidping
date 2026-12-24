import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Moon, Sun } from "lucide-react";

// Blocked storage (sandboxed embeds, privacy settings) throws on access, and
// an unhandled throw here would land in the error boundary — the same guard
// index.html's inline no-flash script already applies. Reads and writes go
// through these helpers only.
function safeStoredTheme(): string | null {
  try {
    return localStorage.getItem("theme");
  } catch {
    return null;
  }
}

function safeStoreTheme(theme: "light" | "dark"): void {
  try {
    localStorage.setItem("theme", theme);
  } catch {
    // The toggle still applies for this page load (in-memory).
  }
}

function getInitialTheme(): "light" | "dark" {
  const stored = safeStoredTheme();
  const prefersDark = window.matchMedia("(prefers-color-scheme: dark)").matches;
  return stored === "dark" || (!stored && prefersDark) ? "dark" : "light";
}

/**
 * Light/dark toggle, ported from dash0
 * (web/dash0/src/components/ui/theme-toggle.tsx) so the public status page
 * matches the operator console's theming mechanism exactly: same
 * localStorage("theme") key, same three effective states (stored light,
 * stored dark, follow-system).
 *
 * The state here starts from the same class index.html's inline no-flash
 * script already applied to <html> before this component ever mounts (see
 * the script in index.html) — this hook just needs to agree with that
 * script's logic so the first render's `theme` state matches what's already
 * on the page, with no visible flip.
 *
 * With no stored preference (follow-system), the toggle also tracks the OS
 * theme live: a change to the system preference re-renders here, mirroring
 * the no-flash script. An explicit stored pick always wins.
 */
export function ThemeToggle({ className }: { className?: string }) {
  const { t } = useTranslation();
  const [theme, setTheme] = useState<"light" | "dark">(getInitialTheme);

  useEffect(() => {
    document.documentElement.classList.toggle("dark", theme === "dark");
  }, [theme]);

  // Follow-system mode: subscribe to OS theme changes. Skipped entirely when
  // the visitor has an explicit stored pick, and the subscription is torn
  // down on unmount.
  useEffect(() => {
    if (safeStoredTheme()) return;
    const media = window.matchMedia("(prefers-color-scheme: dark)");
    const onChange = (event: MediaQueryListEvent) => {
      // A stored pick is explicit and always wins, even if the listener was
      // registered before the visitor toggled.
      if (safeStoredTheme()) return;
      setTheme(event.matches ? "dark" : "light");
    };
    media.addEventListener("change", onChange);
    return () => media.removeEventListener("change", onChange);
  }, []);

  const toggleTheme = () => {
    const newTheme = theme === "light" ? "dark" : "light";
    setTheme(newTheme);
    safeStoreTheme(newTheme);
  };

  return (
    <button
      type="button"
      data-testid="theme-toggle"
      onClick={toggleTheme}
      className={
        className ??
        "inline-flex items-center justify-center rounded-md text-sm font-medium ring-offset-background transition-colors hover:bg-accent hover:text-accent-foreground h-9 w-9"
      }
      aria-label={theme === "light" ? t("switchToDarkMode") : t("switchToLightMode")}
    >
      {theme === "light" ? (
        <Moon className="h-4 w-4" />
      ) : (
        <Sun className="h-4 w-4" />
      )}
    </button>
  );
}
