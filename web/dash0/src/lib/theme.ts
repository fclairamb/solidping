import { useCallback, useEffect, useState } from "react";

/** The four choices of the theme switch. */
export type ThemeChoice = "light" | "dark" | "dark-gray" | "system";

const THEME_KEY = "theme";
const VARIANT_KEY = "themeDarkVariant";

function read(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

function write(key: string, value: string | null) {
  try {
    if (value === null) localStorage.removeItem(key);
    else localStorage.setItem(key, value);
  } catch {
    // Storage may be unavailable (private mode); the visual change still works.
  }
}

/**
 * Stored choice. `theme` is "light", "dark" or absent (System); status0 reads
 * the same key. `themeDarkVariant=gray` only matters when the theme resolves
 * to dark.
 */
export function getStoredThemeChoice(): ThemeChoice {
  const theme = read(THEME_KEY);
  if (theme === "light") return "light";
  if (theme === "dark") return read(VARIANT_KEY) === "gray" ? "dark-gray" : "dark";
  return "system";
}

function systemPrefersDark(): boolean {
  return window.matchMedia("(prefers-color-scheme: dark)").matches;
}

/** Mirror a choice onto `<html>`: `dark`, plus `dark-gray` only when dark. */
export function applyThemeChoice(choice: ThemeChoice) {
  const dark =
    choice === "dark" || choice === "dark-gray" || (choice === "system" && systemPrefersDark());
  const gray =
    dark && (choice === "dark-gray" || (choice === "system" && read(VARIANT_KEY) === "gray"));
  const root = document.documentElement;
  root.classList.toggle("dark", dark);
  root.classList.toggle("dark-gray", gray);
}

/** Persist a choice. System removes `theme` but keeps the variant key. */
export function storeThemeChoice(choice: ThemeChoice) {
  if (choice === "system") {
    write(THEME_KEY, null);
  } else if (choice === "light") {
    write(THEME_KEY, "light");
  } else {
    write(THEME_KEY, "dark");
    write(VARIANT_KEY, choice === "dark-gray" ? "gray" : null);
  }
}

/**
 * Owns the theme choice: persists it, applies it to `<html>`, and while
 * "System" is selected follows `prefers-color-scheme` changes.
 */
export function useThemeChoice(): [ThemeChoice, (choice: ThemeChoice) => void] {
  const [choice, setChoiceState] = useState<ThemeChoice>(getStoredThemeChoice);

  useEffect(() => {
    applyThemeChoice(choice);
    if (choice !== "system") return;
    const mql = window.matchMedia("(prefers-color-scheme: dark)");
    const onChange = () => applyThemeChoice("system");
    mql.addEventListener("change", onChange);
    return () => mql.removeEventListener("change", onChange);
  }, [choice]);

  const setChoice = useCallback((next: ThemeChoice) => {
    storeThemeChoice(next);
    applyThemeChoice(next);
    setChoiceState(next);
  }, []);

  return [choice, setChoice];
}
