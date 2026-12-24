import type { Locator } from "@playwright/test";

/**
 * WCAG 2.x contrast helpers for e2e tests. Everything runs in the browser
 * (page.evaluate) so the numbers come from the same computed styles the user
 * sees: getComputedStyle resolves the theme's oklch() tokens to rgb() (with
 * alpha preserved), and this composites translucent fills over the ancestor
 * backgrounds exactly like the browser paints them — alpha-blending the
 * encoded sRGB bytes, no linear-light round-trip.
 *
 * These are per-element assertions (one element per check, no page-wide
 * scans), so a new low-contrast element elsewhere can never fail an unrelated
 * test — the token-level acceptance ratios live in src/theme-tokens.test.ts.
 */

export interface ContrastResult {
  fg: string;
  bg: string;
  ratio: number;
}

/** Measures the WCAG contrast ratio of a single element's text. */
export async function contrastOf(locator: Locator): Promise<ContrastResult> {
  return locator.evaluate((el) => {
    function parseColor(raw: string): number[] | null {
      raw = (raw || "").trim();
      let m = /rgba?\(([\d.]+)[,\s]+([\d.]+)[,\s]+([\d.]+)(?:[,\s/]+([\d.]+))?\)/.exec(raw);
      if (m) return [Number(m[1]), Number(m[2]), Number(m[3]), m[4] === undefined ? 1 : Number(m[4])];
      // oklch(L C H / alpha) — Chromium keeps oklch in computed styles; this
      // converts it to sRGB the same way the browser paints it (out-of-gamut
      // channels clipped to the cube).
      m = /oklch\(\s*([\d.]+)\s+([\d.]+)\s+([\d.]+)(?:\s*\/\s*([\d.]+%?)?\s*)?\)/.exec(raw);
      if (m) {
        const L = Number(m[1]), C = Number(m[2]), H = Number(m[3]);
        const alpha = m[4] === undefined ? 1 : m[4].endsWith("%") ? Number(m[4].slice(0, -1)) / 100 : Number(m[4]);
        const h = (H * Math.PI) / 180;
        const a = C * Math.cos(h), b = C * Math.sin(h);
        const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3;
        const mm = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3;
        const s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3;
        const lin = [
          4.0767416621 * l - 3.3077115913 * mm + 0.2309699292 * s,
          -1.2684380046 * l + 2.6097574011 * mm - 0.3413193965 * s,
          -0.0041960863 * l - 0.7034186147 * mm + 1.707614701 * s,
        ];
        const rgb = lin.map((v) => {
          const c = Math.min(1, Math.max(0, v));
          const enc = c <= 0.0031308 ? 12.92 * c : 1.055 * c ** (1 / 2.4) - 0.055;
          return Math.round(Math.min(1, Math.max(0, enc)) * 255);
        });
        return [...rgb, alpha];
      }
      return null;
    }

    function composite(bg: number[], fg: number[]): number[] {
      return [0, 1, 2].map((i) => Math.round(fg[i] * fg[3] + bg[i] * (1 - fg[3])));
    }

    // Effective background: the element's own background first; translucent
    // layers blend over the nearest ancestor fill, in paint order (inner
    // over outer). Stops at the first opaque layer; white as the fallback
    // for a fully transparent page.
    function effectiveBackground(el: Element): number[] {
      const layers: number[][] = [];
      for (let node: Element | null = el; node && node.nodeType === 1; node = node.parentElement) {
        const bg = parseColor(getComputedStyle(node).backgroundColor);
        if (bg && bg[3] > 0) layers.push(bg);
        if (bg && bg[3] >= 1) break;
      }
      let out: number[] = [255, 255, 255];
      for (let i = layers.length - 1; i >= 0; i--) out = composite(out, layers[i]);
      return out;
    }

    function luminance(rgb: number[]): number {
      const lin = rgb.map((v: number) => {
        const c = v / 255;
        return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
      });
      return 0.2126 * lin[0] + 0.7152 * lin[1] + 0.0722 * lin[2];
    }

    function ratio(fg: number[], bg: number[]): number {
      const [hi, lo] = [luminance(fg), luminance(bg)].sort((x: number, y: number) => y - x);
      return (hi + 0.05) / (lo + 0.05);
    }

    const style = getComputedStyle(el);
    const fgRaw = parseColor(style.color);
    if (!fgRaw) throw new Error("unparsable color: " + style.color);
    const bgRaw = effectiveBackground(el);
    // Text color itself may be translucent: composite it over the background.
    const fg = fgRaw[3] >= 1 ? fgRaw.slice(0, 3) : composite(bgRaw, fgRaw);
    return {
      fg: "rgb(" + fg.join(", ") + ")",
      bg: "rgb(" + bgRaw.join(", ") + ")",
      ratio: Math.round(ratio(fg, bgRaw) * 1000) / 1000,
    };
  });
}
