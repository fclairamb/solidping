import type { StatusPageTheme, StatusPageThemeTokens } from "@/api/hooks";
import { HEX_COLOR, THEME_TOKEN_KEYS, type ThemeTokenKey } from "@/lib/status-page-themes";

/**
 * Themes as JSON, to move one between pages, organizations and instances.
 *
 * The document is the bare `settings.theme` object: the same file works with
 * `sp status-pages update --theme-file` and in an API payload.
 */

export const MAX_THEME_RADIUS = 24;

export type ThemeJsonErrorCode = "json" | "empty" | "object" | "unknown" | "color" | "radius";

export interface ThemeJsonError {
  code: ThemeJsonErrorCode;
  /** Path of the offending field (`dark.card`); absent for the whole document. */
  field?: string;
}

export type ThemeJsonResult =
  | { theme: StatusPageTheme; errors?: undefined }
  | { theme?: undefined; errors: ThemeJsonError[] };

/** Drops unset tokens and empty modes; `null` when nothing is left. */
export function normalizeTheme(theme: StatusPageTheme | null | undefined): StatusPageTheme | null {
  if (!theme) return null;
  const out: StatusPageTheme = {};
  if (typeof theme.radius === "number") out.radius = theme.radius;
  for (const mode of ["light", "dark"] as const) {
    const tokens: StatusPageThemeTokens = {};
    for (const key of THEME_TOKEN_KEYS) {
      const value = theme[mode]?.[key];
      if (value !== undefined) tokens[key] = value;
    }
    if (Object.keys(tokens).length > 0) out[mode] = tokens;
  }
  return Object.keys(out).length > 0 ? out : null;
}

export function serializeTheme(theme: StatusPageTheme): string {
  return `${JSON.stringify(theme, null, 2)}\n`;
}

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/**
 * Reads a theme document with the server's rules (statuspages/theme.go), but
 * reports every invalid field at once. `null` fields count as unset.
 */
export function parseThemeJson(text: string): ThemeJsonResult {
  let doc: unknown;
  try {
    doc = JSON.parse(text);
  } catch {
    return { errors: [{ code: "json" }] };
  }
  if (!isObject(doc)) return { errors: [{ code: "json" }] };

  const errors: ThemeJsonError[] = [];
  const theme: StatusPageTheme = {};

  for (const [key, value] of Object.entries(doc)) {
    if (key === "radius") {
      if (value === null) continue;
      if (typeof value === "number" && Number.isInteger(value) && value >= 0 && value <= MAX_THEME_RADIUS) {
        theme.radius = value;
      } else {
        errors.push({ code: "radius", field: key });
      }
    } else if (key === "light" || key === "dark") {
      if (value === null) continue;
      if (!isObject(value)) {
        errors.push({ code: "object", field: key });
        continue;
      }
      const tokens: StatusPageThemeTokens = {};
      for (const [token, color] of Object.entries(value)) {
        const field = `${key}.${token}`;
        if (!(THEME_TOKEN_KEYS as readonly string[]).includes(token)) {
          errors.push({ code: "unknown", field });
        } else if (typeof color === "string" && HEX_COLOR.test(color)) {
          tokens[token as ThemeTokenKey] = color.toLowerCase();
        } else if (color !== null) {
          errors.push({ code: "color", field });
        }
      }
      theme[key] = tokens;
    } else {
      errors.push({ code: "unknown", field: key });
    }
  }

  if (errors.length > 0) return { errors };
  const normalized = normalizeTheme(theme);
  return normalized ? { theme: normalized } : { errors: [{ code: "empty" }] };
}
