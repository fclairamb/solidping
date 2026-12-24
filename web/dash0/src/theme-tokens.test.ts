import { describe, expect, it } from "vitest";
import { readFileSync } from "node:fs";
import { join } from "node:path";

// The token values live in index.css and the acceptance criteria are
// CONTRAST ratios, which a class-name test cannot see. This parses the real
// stylesheet, converts every oklch() the criteria name to sRGB the way a
// browser paints it on an sRGB screen (out-of-gamut channels clipped), and
// computes the WCAG ratio. Change a token so a label becomes unreadable and
// this goes red. Spec 2026-09-24-01 set the base palette; the flat redesign
// replaced its gradients with the solid --primary-fill, and the tonal pass
// brought back one gradient, --primary-gradient, painted over that fill.

const css = readFileSync(join(__dirname, "index.css"), "utf8");

function block(selector: string): Record<string, string> {
  // Anchored at a line start: ".dark {" is also a substring of ":root.dark {".
  const start = css.indexOf(`\n${selector} {`);
  if (start < 0) throw new Error(`no ${selector} block in index.css`);
  const end = css.indexOf("\n}", start);
  const body = css.slice(start, end).replace(/\/\*[\s\S]*?\*\//g, "");
  const out: Record<string, string> = {};
  for (const m of body.matchAll(/--([\w-]+):\s*([^;]+);/g)) {
    out[m[1]] = m[2].replace(/\s+/g, " ").trim();
  }
  return out;
}

const light = block(":root");
const dark = block(".dark");
// Sidebar-only dark overrides, on <html> alone (spec 2026-09-24-02).
const rootDark = block(":root.dark");

type Oklch = [number, number, number];

function parseOklch(value: string): Oklch {
  const m = /oklch\(\s*([\d.]+)\s+([\d.]+)\s+([\d.]+)/.exec(value);
  if (!m) throw new Error(`not an oklch() color: ${value}`);
  return [Number(m[1]), Number(m[2]), Number(m[3])];
}

// Every oklch() color in a value, in order (the stops of a linear-gradient).
function gradientStops(value: string): Oklch[] {
  return [...value.matchAll(/oklch\([^)]*\)/g)].map((m) => parseOklch(m[0]));
}

function luminance([L, C, H]: Oklch): number {
  const h = (H * Math.PI) / 180;
  const a = C * Math.cos(h);
  const b = C * Math.sin(h);
  const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3;
  const m = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3;
  const s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3;
  const linear = [
    4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s,
    -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s,
    -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s,
  ];
  // Clip to the sRGB gamut and quantize to 8 bits, as the painted pixel is.
  const [r, g, bl] = linear.map((v) => {
    const c = Math.min(1, Math.max(0, v));
    const encoded = c <= 0.0031308 ? 12.92 * c : 1.055 * c ** (1 / 2.4) - 0.055;
    const byte = Math.round(Math.min(1, Math.max(0, encoded)) * 255) / 255;
    return byte <= 0.04045 ? byte / 12.92 : ((byte + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * bl;
}

function contrast(a: Oklch, b: Oklch): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

type Rgb255 = [number, number, number];

// Same oklch -> linear -> clipped sRGB pipeline as luminance(), but stopped
// at the encoded (gamma) 0-255 byte instead of decoding back to linear —
// this is the actual painted pixel, which is what alpha-blending composites.
function toSrgb255([L, C, H]: Oklch): Rgb255 {
  const h = (H * Math.PI) / 180;
  const a = C * Math.cos(h);
  const b = C * Math.sin(h);
  const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3;
  const m = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3;
  const s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3;
  const linear = [
    4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s,
    -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s,
    -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s,
  ];
  return linear.map((v) => {
    const c = Math.min(1, Math.max(0, v));
    const encoded = c <= 0.0031308 ? 12.92 * c : 1.055 * c ** (1 / 2.4) - 0.055;
    return Math.round(Math.min(1, Math.max(0, encoded)) * 255);
  }) as Rgb255;
}

// The browser composites a translucent fill (e.g. bg-destructive/80) over
// whatever sits behind it by alpha-blending the ENCODED sRGB bytes (no
// linear-light round-trip), so this blends in the same space.
function blendOverSrgb(fg: Oklch, alpha: number, bg: Oklch): Rgb255 {
  const [fr, fgc, fb] = toSrgb255(fg);
  const [br, bgc, bb] = toSrgb255(bg);
  return [
    Math.round(fr * alpha + br * (1 - alpha)),
    Math.round(fgc * alpha + bgc * (1 - alpha)),
    Math.round(fb * alpha + bb * (1 - alpha)),
  ];
}

function srgbLuminance([r, g, b]: Rgb255): number {
  const decode = (byte: number) => {
    const c = byte / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * decode(r) + 0.7152 * decode(g) + 0.0722 * decode(b);
}

function contrastRgb(a: Oklch, b: Rgb255): number {
  const [hi, lo] = [luminance(a), srgbLuminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

const SPEC_LIGHT: Record<string, string> = {
  background: "oklch(0.98 0.006 250)",
  foreground: "oklch(0.18 0.03 258)",
  "card-foreground": "oklch(0.18 0.03 258)",
  "popover-foreground": "oklch(0.18 0.03 258)",
  card: "oklch(1 0 0)",
  popover: "oklch(1 0 0)",
  control: "oklch(1 0 0)",
  primary: "oklch(0.55 0.22 262)",
  "primary-foreground": "oklch(0.99 0 0)",
  secondary: "oklch(0.962 0.01 255)",
  muted: "oklch(0.962 0.01 255)",
  "secondary-foreground": "oklch(0.26 0.04 258)",
  "muted-foreground": "oklch(0.5 0.03 255)",
  accent: "oklch(0.95 0.03 255)",
  "accent-foreground": "oklch(0.42 0.18 262)",
  border: "oklch(0.915 0.012 255)",
  input: "oklch(0.87 0.015 255)",
  ring: "oklch(0.55 0.22 262)",
  "chart-1": "oklch(0.55 0.22 262)",
  "chart-5": "oklch(0.55 0.2 285)",
};

const SPEC_DARK: Record<string, string> = {
  background: "oklch(0.145 0.02 262)",
  foreground: "oklch(0.96 0.01 255)",
  "card-foreground": "oklch(0.96 0.01 255)",
  "popover-foreground": "oklch(0.96 0.01 255)",
  card: "oklch(0.185 0.026 262)",
  popover: "oklch(0.185 0.026 262)",
  control: "oklch(0.165 0.024 262)",
  primary: "oklch(0.72 0.15 252)",
  "primary-foreground": "oklch(0.16 0.03 262)",
  secondary: "oklch(0.225 0.03 262)",
  muted: "oklch(0.225 0.03 262)",
  "muted-foreground": "oklch(0.7 0.03 255)",
  accent: "oklch(0.3 0.07 260)",
  "accent-foreground": "oklch(0.92 0.05 255)",
  border: "oklch(0.28 0.035 262)",
  input: "oklch(0.33 0.04 262)",
  ring: "oklch(0.72 0.15 252)",
  "chart-1": "oklch(0.72 0.15 252)",
  "chart-5": "oklch(0.65 0.17 285)",
};

describe("theme tokens", () => {
  it.each([
    ["light", light, SPEC_LIGHT],
    ["dark", dark, SPEC_DARK],
  ] as const)("%s carries the spec's base token values", (_theme, actual, expected) => {
    for (const [name, value] of Object.entries(expected)) {
      expect(actual[name], `--${name}`).toBe(value);
    }
    expect(actual["chart-1"]).toBe(actual.primary);
  });

  it("defines --primary-fill and its white label in both themes, a touch brighter in dark", () => {
    expect(light["primary-fill"]).toBe("oklch(0.53 0.2 262)");
    expect(dark["primary-fill"]).toBe("oklch(0.55 0.2 262)");
    expect(light["primary-fill-foreground"]).toBe("oklch(1 0 0)");
    expect(dark["primary-fill-foreground"]).toBe("oklch(1 0 0)");
    // One blue: both themes share the fill's chroma and hue, and the hue is
    // --primary's.
    const [, lightC, lightH] = parseOklch(light["primary-fill"]);
    const [, darkC, darkH] = parseOklch(dark["primary-fill"]);
    expect([darkC, darkH]).toEqual([lightC, lightH]);
    expect(lightH).toBe(parseOklch(light.primary)[2]);
  });

  it("defines --primary-gradient: three stops of one blue family, identical in both themes", () => {
    expect(light["primary-gradient"]).toBe(
      "linear-gradient(135deg, oklch(0.55 0.17 245) 0%, oklch(0.53 0.21 266) 50%, oklch(0.47 0.2 270) 100%)",
    );
    expect(dark["primary-gradient"]).toBe(light["primary-gradient"]);
    const stops = gradientStops(light["primary-gradient"]);
    expect(stops).toHaveLength(3);
    // Tonal: cyan-blue to electric blue, never into violet (the old
    // gradients ended at hue 275-280).
    for (const [, , H] of stops) {
      expect(H).toBeGreaterThanOrEqual(240);
      expect(H).toBeLessThanOrEqual(270);
    }
    // Lighter to darker, so the hover half (50-100%) is the darker one.
    const Ls = stops.map(([L]) => L);
    expect([...Ls].sort((a, b) => b - a)).toEqual(Ls);
    expect(Ls[2]).toBeLessThan(Ls[0]);
  });

  it("no longer defines the retired gradient tokens, in either theme", () => {
    for (const name of ["accent-gradient", "hero-gradient", "gradient-foreground"]) {
      expect(light[name], `light --${name}`).toBeUndefined();
      expect(dark[name], `dark --${name}`).toBeUndefined();
      expect(css, `--${name} anywhere in index.css`).not.toMatch(new RegExp(`--${name}\\b`));
    }
    // Positive control: the parser does see the background-image tokens that
    // remain (the auth screens' glow, the always-dark sidebar).
    expect(light["page-glow"]).toMatch(/^radial-gradient\(/);
    expect(light["sidebar-gradient"]).toMatch(/^linear-gradient\(/);
  });

  it("defines --page-glow layer by layer, stronger in dark", () => {
    // Every layer's size, position, color and alpha — not a substring.
    expect(light["page-glow"]).toBe(
      "radial-gradient(45% 200px at 12% 0, oklch(0.7 0.15 225 / 0.13), transparent 70%), " +
        "radial-gradient(40% 180px at 65% 0, oklch(0.5 0.23 275 / 0.09), transparent 70%)",
    );
    expect(dark["page-glow"]).toBe(
      "radial-gradient(45% 220px at 12% 0, oklch(0.7 0.15 225 / 0.2), transparent 70%), " +
        "radial-gradient(40% 200px at 65% 0, oklch(0.5 0.23 275 / 0.15), transparent 70%)",
    );
  });

  it("leaves the tokens the spec does not list at their pre-spec values", () => {
    // "Tokens not listed keep their current values" (spec §1).
    const unchanged: [Record<string, string>, string, string][] = [
      [light, "brand", "oklch(0.58 0.22 5)"],
      [light, "brand-foreground", "oklch(0.98 0.01 5)"],
      [light, "brand-muted", "oklch(0.92 0.05 5)"],
      [light, "destructive", "oklch(0.57 0.22 25)"],
      [light, "status-ok", "oklch(0.65 0.2 145)"],
      [light, "status-warning", "oklch(0.75 0.18 85)"],
      [light, "status-error", "oklch(0.6 0.22 25)"],
      [light, "chart-2", "oklch(0.65 0.2 145)"],
      [light, "chart-3", "oklch(0.75 0.18 85)"],
      [light, "chart-4", "oklch(0.6 0.22 25)"],
      [light, "radius", "0.625rem"],
      [dark, "brand", "oklch(0.65 0.2 5)"],
      [dark, "destructive", "oklch(0.65 0.2 25)"],
      [dark, "status-warning", "oklch(0.8 0.16 85)"],
      [dark, "chart-2", "oklch(0.7 0.18 145)"],
      [dark, "chart-3", "oklch(0.8 0.16 85)"],
      [dark, "chart-4", "oklch(0.65 0.2 25)"],
      // The dark table lists foreground / card / popover fg, NOT secondary-fg.
      [dark, "secondary-foreground", "oklch(0.95 0.01 250)"],
    ];
    for (const [tokens, name, value] of unchanged) {
      expect(tokens[name], `${tokens === light ? "light" : "dark"} --${name}`).toBe(value);
    }
  });

  it("defines --chart-degraded as the status-warning color of each theme", () => {
    expect(light["chart-degraded"]).toBe(light["status-warning"]);
    expect(dark["chart-degraded"]).toBe(dark["status-warning"]);
  });

  it("maps --primary-fill in @theme inline and declares the one primary-gradient utility", () => {
    expect(css).toContain("--color-primary-fill: var(--primary-fill);");
    expect(css).toContain("--color-primary-fill-foreground: var(--primary-fill-foreground);");
    expect(css).not.toContain("--color-gradient-foreground");
    // background-IMAGE only, sized 200% so an element shows the lighter half.
    expect(css).toMatch(
      /@utility bg-primary-gradient \{\s*background-image: var\(--primary-gradient\);\s*background-origin: border-box;\s*background-size: 200% 200%;\s*\}/,
    );
    for (const name of ["accent", "hero"]) {
      expect(css).not.toContain(`@utility bg-${name}-gradient`);
    }
    // Positive control: the same matcher finds the utilities that remain.
    expect(css).toMatch(/@utility bg-page-glow \{\s*background-image: var\(--page-glow\);/);
    expect(css).toContain("--color-chart-degraded: var(--chart-degraded);");
  });

  it("keeps elevation neutral and shallow: no tinted or inset shadow tokens", () => {
    for (const name of [
      "shadow-primary",
      "shadow-primary-hover",
      "shadow-destructive",
      "shadow-destructive-hover",
      "inset-shadow-highlight",
      "shadow-tile",
      "shadow-hero",
    ]) {
      expect(css, `--${name}`).not.toMatch(new RegExp(`--${name}:`));
    }
    expect(css).toContain("--shadow-card: 0 1px 2px 0 rgba(15, 23, 42, 0.05);");
    expect(css).toContain(
      "--shadow-card-hover: 0 1px 2px 0 rgba(15, 23, 42, 0.05), 0 6px 16px -6px rgba(15, 23, 42, 0.12);",
    );
    // Every remaining shadow token is a neutral slate drop, never color-mixed
    // from a theme color.
    const shadows = [...css.matchAll(/--(shadow-[\w-]+):\s*([^;]+);/g)];
    expect(shadows.map((m) => m[1]).sort()).toEqual(["shadow-card", "shadow-card-hover"]);
    for (const [, name, value] of shadows) {
      expect(value, `--${name}`).not.toMatch(/color-mix|var\(--/);
    }
  });

  it("keeps the control-surface ordering (page < control <= card; dark recesses controls)", () => {
    const L = (v: string) => parseOklch(v)[0];
    expect(L(light.control)).toBeGreaterThan(L(light.background));
    expect(L(light.control)).toBeLessThanOrEqual(L(light.card));
    expect(L(dark.control)).toBeGreaterThan(L(dark.background));
    expect(L(dark.control)).toBeLessThan(L(dark.card));
  });
});

describe("contrast (acceptance criteria)", () => {
  // The "on" state of switches, checkboxes and steppers sits on the flat
  // --primary-fill; the default button, the page-header tile and the progress
  // fill paint --primary-gradient over it. The button label and the glyphs
  // are white.
  it.each([
    ["light", light],
    ["dark", dark],
  ] as const)(
    "%s: --primary-strong clears 4.5:1 on its bg-primary/10 wash over the page and a card",
    (_theme, tokens) => {
      const strong = parseOklch(tokens["primary-strong"]);
      for (const surface of ["background", "card"] as const) {
        const wash = blendOverSrgb(parseOklch(tokens.primary), 0.1, parseOklch(tokens[surface]));
        expect(
          contrastRgb(strong, wash),
          `primary-strong on primary/10 over ${surface}`,
        ).toBeGreaterThanOrEqual(4.5);
      }
    },
  );

  it("defines --primary-strong as a darker step of primary in light, primary already strong in dark", () => {
    expect(light["primary-strong"]).toBe("oklch(0.5 0.22 262)");
    expect(dark["primary-strong"]).toBe("oklch(0.72 0.15 252)");
    expect(light.primary.length).toBeGreaterThan(0);
    expect(parseOklch(light["primary-strong"]).slice(1)).toEqual(parseOklch(light.primary).slice(1));
    expect(parseOklch(dark["primary-strong"])).toEqual(parseOklch(dark.primary));
    expect(css).toContain("--color-primary-strong: var(--primary-strong);");
  });

  it.each([
    ["light", light],
    ["dark", dark],
  ] as const)("%s: the white label is >= 4.5:1 on --primary-fill at rest", (_theme, tokens) => {
    const white = parseOklch(tokens["primary-fill-foreground"]);
    expect(contrast(white, parseOklch(tokens["primary-fill"]))).toBeGreaterThanOrEqual(4.5);
  });

  it.each([
    ["light", light],
    ["dark", dark],
  ] as const)(
    "%s: the white label is >= 4.5:1 on every stop of --primary-gradient, at rest and on hover",
    (_theme, tokens) => {
      // Rest shows stops 0-1, a hovered button stops 1-2: checking all three
      // covers both halves. Linear interpolation between two stops that both
      // clear 4.5:1 against white stays above it.
      const white = parseOklch(tokens["primary-fill-foreground"]);
      for (const stop of gradientStops(tokens["primary-gradient"])) {
        expect(contrast(white, stop), `stop ${stop.join(" ")}`).toBeGreaterThanOrEqual(4.5);
      }
    },
  );

  it.each([
    ["light", light],
    ["dark", dark],
  ] as const)(
    "%s: the resting half of the gradient separates from the page, the card and the progress track by >= 3:1",
    (_theme, tokens) => {
      // WCAG 1.4.11 non-text contrast, for the progress fill above all: its
      // track is bg-secondary. Only the first two stops ever show at rest.
      const [first, middle] = gradientStops(tokens["primary-gradient"]);
      for (const stop of [first, middle]) {
        for (const surface of ["background", "card", "secondary"] as const) {
          expect(contrast(stop, parseOklch(tokens[surface])), `${surface} vs ${stop.join(" ")}`).toBeGreaterThanOrEqual(3);
        }
      }
    },
  );

  it.each([
    ["light", light],
    ["dark", dark],
  ] as const)(
    "%s: an unlabeled on-state (switch, checkbox) separates from the page and the card by >= 3:1",
    (_theme, tokens) => {
      // WCAG 1.4.11 non-text contrast.
      const fill = parseOklch(tokens["primary-fill"]);
      expect(contrast(fill, parseOklch(tokens.background))).toBeGreaterThanOrEqual(3);
      expect(contrast(fill, parseOklch(tokens.card))).toBeGreaterThanOrEqual(3);
    },
  );

  it("positive control: dark mode's --primary could NOT carry a white label", () => {
    // The reason --primary-fill is its own token: dark --primary is a LIGHT
    // blue meant for text on the dark page. If this ever clears 4.5, the
    // split is no longer needed, or the math above is broken.
    expect(contrast(parseOklch(dark["primary-fill-foreground"]), parseOklch(dark.primary))).toBeLessThan(4.5);
  });

  it.each([
    ["light", light],
    ["dark", dark],
  ] as const)("%s: text-primary on --background is >= 4.5:1", (_theme, tokens) => {
    expect(contrast(parseOklch(tokens.primary), parseOklch(tokens.background))).toBeGreaterThanOrEqual(4.5);
    expect(contrast(parseOklch(tokens.primary), parseOklch(tokens.card))).toBeGreaterThanOrEqual(4.5);
  });

  it.each([
    ["light", light],
    ["dark", dark],
  ] as const)("%s: a solid bg-primary fill keeps a readable --primary-foreground", (_theme, tokens) => {
    expect(
      contrast(parseOklch(tokens["primary-foreground"]), parseOklch(tokens.primary)),
    ).toBeGreaterThanOrEqual(4.5);
  });

  // PR 7a: tinted badges read --primary on the bg-primary/10 composite. In
  // light mode that was 4.45:1 on the card (4.20:1 on the page background) —
  // just under the AA bar for the small badge text. --primary-strong is the
  // same hue/chroma blue darkened so the composite clears 4.5:1; dark's
  // light --primary already passes, so it carries the same value.
  it.each([
    ["light", light],
    ["dark", dark],
  ] as const)("%s: --primary-strong is defined and mapped in @theme inline", (_theme, tokens) => {
    expect(tokens["primary-strong"]).toBeDefined();
    expect(css).toContain("--color-primary-strong: var(--primary-strong);");
  });

  it.each([
    ["light", light],
    ["dark", dark],
  ] as const)(
    "%s: text-primary-strong is >= 4.5:1 on the bg-primary/10 tint, over the page and the card",
    (_theme, tokens) => {
      const strong = parseOklch(tokens["primary-strong"]);
      // The browser alpha-blends the encoded sRGB bytes, so the tinted
      // surfaces are composites, same pipeline as the destructive/80 tests.
      for (const surface of ["background", "card"] as const) {
        const tinted = blendOverSrgb(parseOklch(tokens.primary), 0.1, parseOklch(tokens[surface]));
        expect(contrastRgb(strong, tinted), `on bg-primary/10 over ${surface}`).toBeGreaterThanOrEqual(4.5);
      }
    },
  );

  it("positive control: light --primary misses 4.5:1 on the bg-primary/10 tint (why --primary-strong exists)", () => {
    const tintedCard = blendOverSrgb(parseOklch(light.primary), 0.1, parseOklch(light.card));
    expect(contrastRgb(parseOklch(light.primary), tintedCard)).toBeLessThan(4.5);
    // Dark --primary stays a valid text color on the tint, so strong === primary.
    expect(dark["primary-strong"]).toBe(dark.primary);
  });

  it("--primary-strong keeps --primary's hue and chroma family in each theme", () => {
    const [, lc, lh] = parseOklch(light["primary-strong"]);
    const [, lp, lpp] = parseOklch(light.primary);
    expect(lh).toBe(lpp);
    expect(lc).toBeCloseTo(lp, 5);
  });
});

// Spec 2026-09-24-07: text-destructive-foreground was used 19 times with no
// matching token, so Tailwind generated no CSS for it (worse than nothing —
// tailwind-merge dropped the working class it replaced). The label is white
// in both themes; dark mode keeps --destructive (it is also ~197 text-
// destructive usages on dark surfaces) and instead darkens the button FILL
// (dark:bg-destructive/80, dark:hover:bg-destructive/70 in button.tsx).
describe("destructive-foreground token", () => {
  it("is defined in both :root and .dark, and mapped in @theme inline", () => {
    expect(light["destructive-foreground"]).toBe("oklch(1 0 0)");
    expect(dark["destructive-foreground"]).toBe("oklch(1 0 0)");
    expect(css).toContain(
      "--color-destructive-foreground: var(--destructive-foreground);",
    );
  });

  it("stays >= 4.5:1 on every fill it can sit on, at rest and on hover, in both themes", () => {
    const white = parseOklch(light["destructive-foreground"]);

    // Light: the label sits directly on the (now-darkened) --destructive
    // fill; on hover the fill goes to destructive/90.
    expect(contrast(white, parseOklch(light.destructive))).toBeGreaterThanOrEqual(4.5);
    expect(
      contrastRgb(white, blendOverSrgb(parseOklch(light.destructive), 0.9, parseOklch(light.card))),
    ).toBeGreaterThanOrEqual(4.5);

    // Dark: --destructive itself stays at 0.65 (unchanged), so the label
    // reads the darker dark:bg-destructive/80 fill at rest and /70 on hover.
    expect(
      contrastRgb(white, blendOverSrgb(parseOklch(dark.destructive), 0.8, parseOklch(dark.card))),
    ).toBeGreaterThanOrEqual(4.5);
    expect(
      contrastRgb(white, blendOverSrgb(parseOklch(dark.destructive), 0.7, parseOklch(dark.card))),
    ).toBeGreaterThanOrEqual(4.5);
  });

  it("leaves dark --destructive unmodified, so text-destructive on the dark page is unchanged", () => {
    expect(dark.destructive).toBe("oklch(0.65 0.2 25)");
  });
});

// Spec 2026-09-24-02: the sidebar is always dark navy. Its tokens live on
// <html> only (:root and :root.dark) because the sidebar element itself
// carries class="dark": anything declared under the generic .dark block would
// be re-applied there and pin the sidebar to its dark-mode values in light mode.
describe("always-dark sidebar tokens", () => {
  const SIDEBAR_LIGHT: Record<string, string> = {
    sidebar: "oklch(0.18 0.05 263)",
    "sidebar-gradient":
      "linear-gradient(180deg, oklch(0.21 0.055 262), oklch(0.145 0.04 265))",
    "sidebar-foreground": "oklch(0.92 0.02 255)",
    "sidebar-muted-foreground": "oklch(0.66 0.04 255)",
    "sidebar-accent": "oklch(1 0 0 / 0.05)",
    "sidebar-accent-foreground": "oklch(0.98 0.01 255)",
    "sidebar-active":
      "linear-gradient(90deg, oklch(0.62 0.2 245 / 0.38), oklch(0.62 0.2 245 / 0.06))",
    "sidebar-primary": "oklch(0.75 0.14 220)",
    "sidebar-border": "oklch(0.27 0.05 262)",
    "sidebar-ring": "oklch(0.72 0.15 252)",
  };
  // Only the three the spec deepens; everything else is shared by inheritance.
  const SIDEBAR_DARK: Record<string, string> = {
    sidebar: "oklch(0.125 0.035 263)",
    "sidebar-gradient":
      "linear-gradient(180deg, oklch(0.14 0.04 262), oklch(0.11 0.03 265))",
    "sidebar-border": "oklch(0.22 0.035 262)",
  };

  it("declares the light values on :root", () => {
    for (const [name, value] of Object.entries(SIDEBAR_LIGHT)) {
      expect(light[name], `--${name}`).toBe(value);
    }
  });

  it("declares only the deeper dark values on :root.dark", () => {
    expect(rootDark).toEqual(SIDEBAR_DARK);
  });

  it("never declares a --sidebar-* token in the generic .dark block", () => {
    // The whole point: .dark matches the sidebar element in LIGHT mode too.
    expect(Object.keys(dark).filter((name) => name.startsWith("sidebar"))).toEqual([]);
  });

  it("keeps the sidebar text readable on every stop of the navy, in both themes", () => {
    const surfaces = [
      parseOklch(light.sidebar),
      ...gradientStops(light["sidebar-gradient"]),
      parseOklch(rootDark.sidebar),
      ...gradientStops(rootDark["sidebar-gradient"]),
    ];
    expect(surfaces).toHaveLength(6);
    for (const surface of surfaces) {
      expect(contrast(parseOklch(light["sidebar-foreground"]), surface)).toBeGreaterThanOrEqual(7);
      expect(contrast(parseOklch(light["sidebar-accent-foreground"]), surface)).toBeGreaterThanOrEqual(7);
      // Group labels and the org name are small text: 4.5:1.
      expect(contrast(parseOklch(light["sidebar-muted-foreground"]), surface)).toBeGreaterThanOrEqual(4.5);
      // The active marker is a non-text indicator: 3:1.
      expect(contrast(parseOklch(light["sidebar-primary"]), surface)).toBeGreaterThanOrEqual(3);
    }
    // Things inside the dark-scoped sidebar that read the ordinary dark tokens.
    for (const surface of gradientStops(light["sidebar-gradient"])) {
      expect(contrast(parseOklch(dark["muted-foreground"]), surface)).toBeGreaterThanOrEqual(4.5);
      expect(contrast(parseOklch(dark.foreground), surface)).toBeGreaterThanOrEqual(7);
    }
  });

  it("exposes the sidebar utilities and the muted-foreground color mapping", () => {
    expect(css).toMatch(/@utility bg-sidebar-gradient \{\s*background-image: var\(--sidebar-gradient\);/);
    expect(css).toMatch(/@utility bg-sidebar-active \{\s*background-image: var\(--sidebar-active\);/);
    expect(css).toMatch(/@utility bg-page-glow \{\s*background-image: var\(--page-glow\);/);
    expect(css).toContain("--color-sidebar-muted-foreground: var(--sidebar-muted-foreground);");
  });
});

// Spec 2026-09-24-03: the auth screens' aurora panel sits on the sidebar navy
// and its accent is a token, not a hardcoded crimson.
describe("aurora tokens", () => {
  it("declares the aurora colors on :root only (identical in both themes)", () => {
    expect(light["aurora-accent"]).toBe("oklch(0.85 0.12 220)");
    expect(light["aurora-cyan"]).toBe("oklch(0.7 0.15 225)");
    expect(dark["aurora-accent"]).toBeUndefined();
    expect(dark["aurora-cyan"]).toBeUndefined();
    expect(rootDark["aurora-accent"]).toBeUndefined();
  });

  it("keeps the accent readable on every stop of the navy, in both themes", () => {
    const accent = parseOklch(light["aurora-accent"]);
    const stops = [
      ...gradientStops(light["sidebar-gradient"]),
      ...gradientStops(rootDark["sidebar-gradient"]),
    ];
    expect(stops).toHaveLength(4);
    for (const stop of stops) {
      // It colors a word of the 30px headline AND the small feature checks
      // (non-text), so hold it to the normal-text 4.5:1 bar anyway.
      expect(contrast(accent, stop)).toBeGreaterThanOrEqual(4.5);
    }
  });

  it("exposes the aurora colors to Tailwind", () => {
    expect(css).toContain("--color-aurora-accent: var(--aurora-accent);");
    expect(css).toContain("--color-aurora-cyan: var(--aurora-cyan);");
  });
});
