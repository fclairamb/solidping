import type { Locator } from "@playwright/test";

type Rgb = [number, number, number];

function parseRgb(value: string): { rgb: Rgb; alpha: number } {
  const ok = /^oklch\(([^)]+)\)$/.exec(value.trim());
  if (ok) {
    const parts = ok[1].split(/[\s/]+/).filter(Boolean);
    const L = Number(parts[0]);
    const C = Number(parts[1]);
    const H = Number(parts[2]);
    const alpha = parts.length > 3 ? Number(parts[3]) : 1;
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
    const rgb = linear.map((v) => {
      const c = Math.min(1, Math.max(0, v));
      const e = c <= 0.0031308 ? 12.92 * c : 1.055 * c ** (1 / 2.4) - 0.055;
      return Math.round(Math.min(1, Math.max(0, e)) * 255);
    }) as Rgb;
    return { rgb, alpha };
  }
  const lab = /^oklab\(([^)]+)\)$/.exec(value.trim());
  if (lab) {
    const parts = lab[1].split(/[\s/]+/).filter(Boolean);
    const L = Number(parts[0]);
    const a = Number(parts[1]);
    const b = Number(parts[2]);
    const alpha = parts.length > 3 ? Number(parts[3]) : 1;
    const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3;
    const m = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3;
    const s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3;
    const linear = [
      4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s,
      -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s,
      -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s,
    ];
    const rgb = linear.map((v) => {
      const c = Math.min(1, Math.max(0, v));
      const e = c <= 0.0031308 ? 12.92 * c : 1.055 * c ** (1 / 2.4) - 0.055;
      return Math.round(Math.min(1, Math.max(0, e)) * 255);
    }) as Rgb;
    return { rgb, alpha };
  }
  const m = /rgba?\(([^)]+)\)/.exec(value);
  if (!m) throw new Error(`unsupported color: ${value}`);
  const parts = m[1].split(/[\s,/]+/).filter(Boolean).map(Number);
  return {
    rgb: [parts[0], parts[1], parts[2]],
    alpha: parts.length > 3 ? parts[3] : 1,
  };
}

function composite(top: Rgb, alpha: number, bottom: Rgb): Rgb {
  return [
    Math.round(top[0] * alpha + bottom[0] * (1 - alpha)),
    Math.round(top[1] * alpha + bottom[1] * (1 - alpha)),
    Math.round(top[2] * alpha + bottom[2] * (1 - alpha)),
  ];
}

function relativeLuminance([r, g, b]: Rgb): number {
  const lin = (byte: number) => {
    const c = byte / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
}

export function contrastRatio(fg: Rgb, bg: Rgb): number {
  const [hi, lo] = [relativeLuminance(fg), relativeLuminance(bg)].sort(
    (a, b) => b - a,
  );
  return (hi + 0.05) / (lo + 0.05);
}

/**
 * Effective WCAG contrast of an element's text against the composited,
 * opaque background of its ancestor chain (alpha-blended in sRGB).
 */
export async function elementContrast(
  locator: Locator,
): Promise<{ ratio: number; fg: string; bg: string }> {
  const colors = await locator.evaluate((el) => {
    const chain: string[] = [];
    let n: Element | null = el;
    while (n) {
      const bg = getComputedStyle(n).backgroundColor;
      if (bg && bg !== "transparent" && bg !== "rgba(0, 0, 0, 0)") {
        chain.unshift(bg);
      }
      n = n.parentElement;
    }
    return { fg: getComputedStyle(el).color, chain };
  });
  let bg: Rgb = [255, 255, 255];
  for (const c of colors.chain) {
    const p = parseRgb(c);
    bg = composite(p.rgb, p.alpha, bg);
  }
  const fgParsed = parseRgb(colors.fg);
  const fg = composite(fgParsed.rgb, fgParsed.alpha, bg);
  return {
    ratio: contrastRatio(fg, bg),
    fg: colors.fg,
    bg: `rgb(${bg.join(", ")})`,
  };
}
