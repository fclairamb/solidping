import { describe, expect, it } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";

// Regression guard for issue #1566: browser autofill painted a light
// background under the page's light text in dark mode (the subscribe email
// field and the private-page unlock password). The fix lives in index.css and
// must keep the background/foreground theme tokens for both the -webkit- and
// standard autofill pseudo-classes.

const css = readFileSync(join(__dirname, "index.css"), "utf8");

type Rule = { selectors: string[]; body: string };

function autofillRules(source: string): Rule[] {
  const rules: Rule[] = [];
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

function declarations(body: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const m of body.matchAll(/([-\w]+)\s*:\s*([^;]+);?/g)) {
    out[m[1].toLowerCase()] = m[2].replace(/\s+/g, " ").trim();
  }
  return out;
}

describe("autofilled inputs keep the themed surface (#1566)", () => {
  it("positive control: a hard-coded light autofill fill is rejected", () => {
    const rules = autofillRules("input:autofill { background-color: white; }");
    expect(rules).toHaveLength(1);
    expect(declarations(rules[0].body)["box-shadow"]).toBeUndefined();
  });

  it("overrides both the -webkit- and standard autofill pseudo-classes", () => {
    const rules = autofillRules(css);
    for (const pseudo of [":-webkit-autofill", ":autofill"]) {
      const matching = rules.filter((r) => r.selectors.some((s) => s.includes(pseudo)));
      expect(matching.length, `no ${pseudo} rule`).toBeGreaterThan(0);
      const selectors = matching.flatMap((r) => r.selectors);
      for (const element of ["input", "textarea", "select"]) {
        expect(selectors.some((s) => s.includes(`${element}${pseudo}`))).toBe(true);
      }
      for (const rule of matching) {
        const d = declarations(rule.body);
        expect(d["background-color"]).toBe("var(--background)");
        expect(d["box-shadow"]).toBe("0 0 0 1000px var(--background) inset");
        expect(d["-webkit-text-fill-color"]).toBe("var(--foreground)");
        expect(d["color"]).toBe("var(--foreground)");
      }
    }
  });

  it("autofill rules use theme tokens only", () => {
    for (const rule of autofillRules(css)) {
      expect(rule.body).not.toMatch(/\b(?:white|black)\b|#[0-9a-f]{3,8}\b|rgba?\(/i);
    }
  });
});
