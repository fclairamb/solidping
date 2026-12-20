import { describe, expect, it } from "vitest";
import { readFileSync } from "node:fs";
import { join } from "node:path";

// Regression guard for issue #1566: picking a browser autofill suggestion on an
// input painted the browser's light background under the app's light text in
// dark mode (a blank white box). The fix lives in index.css: for every
// autofill pseudo-class the control fill (--control) and foreground
// (--foreground) must be restored. A class-name test cannot see a UA-painted
// background, so this parses the real stylesheet the way theme-tokens.test.ts
// does.

const css = readFileSync(join(__dirname, "index.css"), "utf8");

type Rule = { selectors: string[]; body: string };

/** Top-level rules whose selector touches an autofill pseudo-class. */
function autofillRules(source: string): Rule[] {
  const rules: Rule[] = [];
  // Strip comments so prose mentioning :-webkit-autofill never matches.
  const stripped = source.replace(/\/\*[\s\S]*?\*\//g, "");
  for (const m of stripped.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
    const selectors = m[1]
      .split(",")
      .map((s) => s.trim())
      .filter(Boolean);
    if (!selectors.some((s) => /:(?:-webkit-)?autofill\b/.test(s))) continue;
    rules.push({ selectors, body: m[2] });
  }
  return rules;
}

/** Declarations (lower-cased property names) of a rule, whitespace-normalized. */
function declarations(body: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const m of body.matchAll(/([-\w]+)\s*:\s*([^;]+);?/g)) {
    out[m[1].toLowerCase()] = m[2].replace(/\s+/g, " ").trim();
  }
  return out;
}

const TOUCHED = ["input", "textarea", "select"];

describe("autofilled inputs keep the themed control surface (#1566)", () => {
  it("positive control: a light autofill fill is rejected by the guard", () => {
    const bad = "input:-webkit-autofill { background-color: white; -webkit-text-fill-color: #fff; }";
    const rules = autofillRules(bad);
    expect(rules).toHaveLength(1);
    const d = declarations(rules[0].body);
    expect(d["box-shadow"]).toBeUndefined();
    expect(d["-webkit-text-fill-color"]).not.toBe("var(--foreground) !important");
  });

  it("the stylesheet overrides both the -webkit- and standard autofill pseudo-classes", () => {
    const rules = autofillRules(css);
    for (const pseudo of [":-webkit-autofill", ":autofill"]) {
      const matching = rules.filter((r) => r.selectors.some((s) => s.includes(pseudo)));
      expect(matching.length, `no ${pseudo} rule`).toBeGreaterThan(0);
      const selectors = matching.flatMap((r) => r.selectors);
      for (const element of TOUCHED) {
        expect(
          selectors.some((s) => s.includes(`${element}${pseudo}`)),
          `${element}${pseudo} is not styled`
        ).toBe(true);
      }
      for (const rule of matching) {
        const d = declarations(rule.body);
        expect(d["background-color"]).toBe("var(--control)");
        expect(d["box-shadow"]).toBe("0 0 0 1000px var(--control) inset");
        expect(d["-webkit-text-fill-color"]).toBe("var(--foreground)");
        expect(d["color"]).toBe("var(--foreground)");
      }
    }
  });

  it("the autofill rules only use theme tokens, never a hard-coded light color", () => {
    for (const rule of autofillRules(css)) {
      const d = declarations(rule.body);
      for (const property of ["background-color", "box-shadow", "color"]) {
        expect(d[property], `${rule.selectors.join(", ")} sets ${property}`).toContain("var(--");
      }
      expect(rule.body).not.toMatch(/\b(?:white|black)\b|#[0-9a-f]{3,8}\b|rgba?\(/i);
    }
  });

  it("--control and --foreground are defined in both themes", () => {
    for (const selector of ["\n:root {", "\n.dark {"]) {
      const start = css.indexOf(selector);
      expect(start, selector).toBeGreaterThanOrEqual(0);
      const body = css.slice(start, css.indexOf("\n}", start));
      expect(body, `${selector} --control`).toMatch(/--control:\s*oklch\(/);
      expect(body, `${selector} --foreground`).toMatch(/--foreground:\s*oklch\(/);
    }
  });
});
