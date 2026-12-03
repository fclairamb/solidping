import type { StatusPageTheme, StatusPageThemeTokens } from "@/api/hooks";

/**
 * Preset gallery of the status page theme editor (spec 2026-11-29-02).
 *
 * Picking a preset COPIES its `theme` into the editor form: no preset id is
 * ever stored, so editing a preset here never changes a saved page.
 */
export interface StatusPageThemePreset {
  id: string;
  name: string;
  theme: StatusPageTheme;
}

export type ThemeTokenKey = keyof StatusPageThemeTokens;

/** The editable tokens, in editor order. */
export const THEME_TOKEN_KEYS: readonly ThemeTokenKey[] = [
  "brand",
  "primary",
  "background",
  "foreground",
  "card",
  "cardForeground",
  "border",
  "statusOk",
  "statusWarning",
  "statusPartial",
  "statusError",
];

/** Tokens that carry the page's identity: an empty dark one reuses the light one. */
export const ACCENT_TOKEN_KEYS: readonly ThemeTokenKey[] = [
  "brand",
  "primary",
  "statusOk",
  "statusWarning",
  "statusPartial",
  "statusError",
];

/** The built-in palette (hex approximations of status0's index.css tokens). */
export const BUILTIN_TOKENS: Record<"light" | "dark", Required<StatusPageThemeTokens>> = {
  light: {
    brand: "#da1d69",
    primary: "#1e64ef",
    background: "#f5f9fc",
    foreground: "#09121f",
    card: "#ffffff",
    cardForeground: "#09121f",
    border: "#dee3eb",
    statusOk: "#11ad32",
    statusWarning: "#e1a200",
    statusPartial: "#f77200",
    statusError: "#e62b34",
  },
  dark: {
    brand: "#ec4b7f",
    primary: "#57a8ff",
    background: "#060a13",
    foreground: "#edf2f9",
    card: "#0c131e",
    cardForeground: "#edf2f9",
    border: "#1f293a",
    statusOk: "#45ba50",
    statusWarning: "#f2b01e",
    statusPartial: "#fd8537",
    statusError: "#f2504a",
  },
};

export const HEX_COLOR = /^#[0-9a-fA-F]{6}$/;

/**
 * The tokens a mode really renders, with the fallbacks of status0's
 * theme-css.ts: dark accents left empty reuse the light ones, then the
 * built-in color fills whatever is still unset.
 */
export function resolveTokens(
  theme: StatusPageTheme,
  mode: "light" | "dark",
): Required<StatusPageThemeTokens> {
  const resolved = { ...BUILTIN_TOKENS[mode] };
  for (const key of THEME_TOKEN_KEYS) {
    const own = theme[mode]?.[key];
    const fallback = mode === "dark" && ACCENT_TOKEN_KEYS.includes(key) ? theme.light?.[key] : undefined;
    const value = own ?? fallback;
    if (value !== undefined) resolved[key] = value;
  }
  return resolved;
}

function channel(hex: string, offset: number): number {
  const value = parseInt(hex.slice(offset, offset + 2), 16) / 255;
  return value <= 0.03928 ? value / 12.92 : Math.pow((value + 0.055) / 1.055, 2.4);
}

function luminance(hex: string): number {
  return 0.2126 * channel(hex, 1) + 0.7152 * channel(hex, 3) + 0.0722 * channel(hex, 5);
}

/** WCAG 2.x contrast ratio of two #rrggbb colors (1 to 21). */
export function contrastRatio(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

export const WCAG_AA = 4.5;

export const STATUS_PAGE_THEME_PRESETS: readonly StatusPageThemePreset[] = [
  {
    id: "default",
    name: "Default",
    theme: { radius: 10, light: { ...BUILTIN_TOKENS.light }, dark: { ...BUILTIN_TOKENS.dark } },
  },
  {
    id: "ocean",
    name: "Ocean",
    theme: {
      radius: 12,
      light: {
        brand: "#0077b6", primary: "#0369a1", background: "#eef6fb", foreground: "#0b2536",
        card: "#ffffff", cardForeground: "#0b2536", border: "#cfe3ef",
        statusOk: "#0f9d6b", statusWarning: "#d99a00", statusError: "#d9363e",
      },
      dark: {
        brand: "#22b8e8", primary: "#38bdf8", background: "#08202e", foreground: "#e6f3fa",
        card: "#0d2b3d", cardForeground: "#e6f3fa", border: "#1a4560",
        statusOk: "#34d399", statusWarning: "#fbbf24", statusError: "#f87171",
      },
    },
  },
  {
    id: "forest",
    name: "Forest",
    theme: {
      radius: 8,
      light: {
        brand: "#2f9e5b", primary: "#15803d", background: "#f1f7f2", foreground: "#14301d",
        card: "#ffffff", cardForeground: "#14301d", border: "#d2e4d7",
        statusOk: "#15803d", statusWarning: "#ca8a04", statusError: "#dc2626",
      },
      dark: {
        brand: "#4ade80", primary: "#4ade80", background: "#0b1a12", foreground: "#e8f5ec",
        card: "#11241a", cardForeground: "#e8f5ec", border: "#21402e",
        statusOk: "#4ade80", statusWarning: "#facc15", statusError: "#f87171",
      },
    },
  },
  {
    id: "sunset",
    name: "Sunset",
    theme: {
      radius: 14,
      light: {
        brand: "#ea580c", primary: "#c2410c", background: "#fff7f0", foreground: "#3a1a0c",
        card: "#ffffff", cardForeground: "#3a1a0c", border: "#f3d9c6",
        statusOk: "#15803d", statusWarning: "#d97706", statusError: "#b91c1c",
      },
      dark: {
        brand: "#fb923c", primary: "#fb923c", background: "#1f1210", foreground: "#fdeee4",
        card: "#2a1915", cardForeground: "#fdeee4", border: "#4a2c22",
        statusOk: "#4ade80", statusWarning: "#fbbf24", statusError: "#f87171",
      },
    },
  },
  {
    id: "graphite",
    name: "Graphite",
    theme: {
      radius: 4,
      light: {
        brand: "#52525b", primary: "#3f3f46", background: "#f4f4f5", foreground: "#18181b",
        card: "#ffffff", cardForeground: "#18181b", border: "#d4d4d8",
        statusOk: "#16a34a", statusWarning: "#ca8a04", statusError: "#dc2626",
      },
      dark: {
        brand: "#a1a1aa", primary: "#d4d4d8", background: "#121214", foreground: "#f4f4f5",
        card: "#1b1b1e", cardForeground: "#f4f4f5", border: "#3f3f46",
        statusOk: "#4ade80", statusWarning: "#facc15", statusError: "#f87171",
      },
    },
  },
  {
    id: "high-contrast",
    name: "High contrast",
    theme: {
      radius: 0,
      light: {
        brand: "#0000ee", primary: "#0000ee", background: "#ffffff", foreground: "#000000",
        card: "#ffffff", cardForeground: "#000000", border: "#000000",
        statusOk: "#006400", statusWarning: "#8a5a00", statusError: "#b00020",
      },
      dark: {
        brand: "#ffff00", primary: "#ffff00", background: "#000000", foreground: "#ffffff",
        card: "#000000", cardForeground: "#ffffff", border: "#ffffff",
        statusOk: "#00ff00", statusWarning: "#ffcc00", statusError: "#ff6b6b",
      },
    },
  },
];
