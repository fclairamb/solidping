/**
 * Renders a status page's structured `settings.theme` (spec 2026-11-29-01) as
 * CSS custom properties.
 *
 * Two blocks, both with the specificity of the built-in `:root` / `.dark`
 * token blocks in index.css, so the theme wins over them by document order and
 * the operator's custom CSS (rendered after) still wins over the theme:
 *
 *   :root:where(:not(.dark)) { … }   light
 *   .dark { … }                      dark
 *
 * The light selector excludes `.dark` because `.dark` sits on the same element
 * as `:root`: a bare light `:root { … }` would also apply in dark mode.
 */

export interface ThemeTokens {
  brand?: string;
  primary?: string;
  background?: string;
  foreground?: string;
  card?: string;
  cardForeground?: string;
  border?: string;
  statusOk?: string;
  statusWarning?: string;
  statusPartial?: string;
  statusError?: string;
}

export interface ThemeSettings {
  radius?: number;
  light?: ThemeTokens;
  dark?: ThemeTokens;
}

/** Tokens that carry the page's identity: a light-only value also applies in dark. */
const ACCENT_KEYS = [
  "brand",
  "primary",
  "statusOk",
  "statusWarning",
  "statusPartial",
  "statusError",
] as const;

const HEX = /^#[0-9a-fA-F]{6}$/;

/** WCAG relative luminance of a #rrggbb color. */
export function relativeLuminance(hex: string): number {
  const channel = (offset: number) => {
    const value = parseInt(hex.slice(offset, offset + 2), 16) / 255;
    return value <= 0.03928 ? value / 12.92 : Math.pow((value + 0.055) / 1.055, 2.4);
  };
  return 0.2126 * channel(1) + 0.7152 * channel(3) + 0.0722 * channel(5);
}

/** `#000000` or `#ffffff`, whichever reads better on `background`. */
export function foregroundFor(background: string): string {
  // sqrt(1.05 * 0.05) - 0.05: the luminance where black and white tie.
  return relativeLuminance(background) > 0.179 ? "#000000" : "#ffffff";
}

/**
 * Mix of a status color with the page foreground, standing in for the built-in
 * darkened/lightened `--status-*-foreground` text tone. 45% keeps the result
 * within a few lightness points of the built-in pairs in both modes.
 */
function statusForeground(variable: string): string {
  return `color-mix(in oklab, var(${variable}) 45%, var(--foreground))`;
}

function modeDeclarations(
  own: ThemeTokens | undefined,
  fallback: ThemeTokens | undefined,
  radius: number | undefined,
): string[] {
  const tokens: ThemeTokens = { ...own };
  for (const key of ACCENT_KEYS) {
    if (tokens[key] === undefined && fallback?.[key] !== undefined) tokens[key] = fallback[key];
  }

  const out: string[] = [];
  const set = (name: string, value: string) => out.push(`${name}: ${value};`);
  const valid = (value: string | undefined): value is string => value !== undefined && HEX.test(value);

  if (valid(tokens.primary)) {
    set("--primary", tokens.primary);
    set("--primary-foreground", foregroundFor(tokens.primary));
    set("--primary-gradient", tokens.primary);
    set("--gradient-foreground", foregroundFor(tokens.primary));
    set("--ring", tokens.primary);
    set("--chart-1", tokens.primary);
  }
  if (valid(tokens.brand)) {
    set("--brand", tokens.brand);
    set("--brand-foreground", foregroundFor(tokens.brand));
  }
  if (valid(tokens.background)) set("--background", tokens.background);
  if (valid(tokens.foreground)) set("--foreground", tokens.foreground);
  if (valid(tokens.card)) {
    set("--card", tokens.card);
    set("--popover", tokens.card);
  }
  if (valid(tokens.cardForeground)) {
    set("--card-foreground", tokens.cardForeground);
    set("--popover-foreground", tokens.cardForeground);
  }
  if (valid(tokens.border)) set("--border", tokens.border);

  const statuses = [
    ["--status-ok", tokens.statusOk],
    ["--status-warning", tokens.statusWarning],
    ["--status-partial", tokens.statusPartial],
    ["--status-error", tokens.statusError],
  ] as const;
  for (const [variable, value] of statuses) {
    if (!valid(value)) continue;
    set(variable, value);
    set(`${variable}-foreground`, statusForeground(variable));
  }

  if (radius !== undefined) set("--radius", `${radius}px`);

  return out;
}

/** The CSS for a theme; the empty string for an absent or empty theme. */
export function themeToCss(theme: ThemeSettings | null | undefined): string {
  if (!theme) return "";

  const radius = typeof theme.radius === "number" ? theme.radius : undefined;
  const light = modeDeclarations(theme.light, undefined, radius);
  const dark = modeDeclarations(theme.dark, theme.light, radius);

  const blocks: string[] = [];
  if (light.length) blocks.push(`:root:where(:not(.dark)) {\n  ${light.join("\n  ")}\n}`);
  if (dark.length) blocks.push(`.dark {\n  ${dark.join("\n  ")}\n}`);
  return blocks.join("\n");
}
