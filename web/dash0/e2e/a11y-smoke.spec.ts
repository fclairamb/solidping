import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { test, expect, type Page } from "./fixtures";
import AxeBuilder from "@axe-core/playwright";

// D6 — axe-core smoke gate over the key routes, light and dark, with a
// version-controlled allowlist (e2e/a11y-allowlist.json). The gate is the
// automated guard so common violation classes (button-name, target-size,
// color-contrast, aria-prohibited-attr, empty-table-header, heading-order,
// ...) do not regrow: any violation NOT matching an allowlist entry fails
// this spec.
//
// Bounded and deterministic: seven routes × two themes, standard WCAG A/AA
// tags, no seeding beyond the shared `test` org the rest of the suite uses.
// Allowlisted findings are still listed in the attachment so a reviewer can
// watch the transitional set shrink.

const WCAG_TAGS = [
  "wcag2a",
  "wcag2aa",
  "wcag21a",
  "wcag21aa",
  "wcag22a",
  "wcag22aa",
];

interface Allowlist {
  allowlist: Record<string, Record<string, string[]>>;
}

const allowlistPath = join(
  dirname(fileURLToPath(import.meta.url)),
  "a11y-allowlist.json",
);
const { allowlist }: Allowlist = JSON.parse(readFileSync(allowlistPath, "utf8"));

/** Enable the app's class-based dark theme before any app script runs. */
async function withDarkTheme(page: Page): Promise<void> {
  await page.addInitScript(() => {
    window.localStorage.setItem("theme", "dark");
  });
}

interface Violation {
  id: string;
  impact: string | null;
  nodes: { target: string[] }[];
}

function selectorText(targets: string[]): string {
  return targets.join(" ");
}

/**
 * True when the violation is documented in the allowlist for this route:
 * the rule id must match and (unless the entry is "*") one of the node
 * targets must contain the recorded selector substring.
 */
function isAllowlisted(route: string, violation: Violation): boolean {
  const rules = allowlist[route] ?? {};
  const entries = rules[violation.id];
  if (!entries) return false;
  if (entries.includes("*")) return true;
  return violation.nodes.some((node) =>
    entries.some((entry) => selectorText(node.target).includes(entry)),
  );
}

async function scan(
  page: Page,
  route: string,
): Promise<{ unallowed: Violation[]; allowed: Violation[] }> {
  const results = await new AxeBuilder({ page })
    .withTags(WCAG_TAGS)
    .analyze();
  const violations = results.violations as unknown as Violation[];
  const unallowed = violations.filter((v) => !isAllowlisted(route, v));
  const allowed = violations.filter((v) => isAllowlisted(route, v));
  return { unallowed, allowed };
}

function describeViolations(violations: Violation[]): string {
  return violations
    .map(
      (v) =>
        `${v.id} (${v.impact ?? "?"}): ${v.nodes
          .slice(0, 3)
          .map((n) => selectorText(n.target))
          .join("; ")}${v.nodes.length > 3 ? ` … +${v.nodes.length - 3} more` : ""}`,
    )
    .join("\n");
}

const AUTHED_ROUTES: { route: string; path: string }[] = [
  { route: "dashboard", path: "orgs/test" },
  { route: "checks", path: "orgs/test/checks" },
  { route: "check-new", path: "orgs/test/checks/new" },
  { route: "incidents", path: "orgs/test/incidents" },
  { route: "members", path: "orgs/test/organization/members" },
  { route: "design-reference", path: "orgs/test/design-reference" },
];

test.describe("a11y smoke (axe-core, WCAG A/AA)", () => {
  test.describe.configure({ mode: "serial" });

  for (const theme of ["light", "dark"] as const) {
    for (const { route, path } of AUTHED_ROUTES) {
      test(`${route} (${theme}) has no unallowlisted WCAG A/AA violations`, async ({
        authenticatedPage,
      }) => {
        const page = authenticatedPage;
        if (theme === "dark") await withDarkTheme(page);
        await page.goto(path);
        // Give React Query a beat to settle so we scan the rendered page,
        // not a skeleton flash.
        await page.waitForLoadState("networkidle");
        const { unallowed, allowed } = await scan(page, route);
        if (allowed.length > 0) {
          console.log(
            `[a11y-smoke] ${route} (${theme}) allowlisted:\n${describeViolations(allowed)}`,
          );
        }
        expect(
          unallowed,
          `Unallowlisted axe violations on ${route} (${theme}). Fix the page or, only for transitional findings, extend e2e/a11y-allowlist.json:\n${describeViolations(unallowed)}`,
        ).toEqual([]);
      });
    }
  }

  for (const theme of ["light", "dark"] as const) {
    test(`login (${theme}) has no unallowlisted WCAG A/AA violations`, async ({
      page,
    }) => {
      if (theme === "dark") await withDarkTheme(page);
      await page.goto("orgs/test/login");
      await page.waitForLoadState("networkidle");
      const { unallowed } = await scan(page, "login");
      expect(
        unallowed,
        `Unallowlisted axe violations on login:\n${describeViolations(unallowed)}`,
      ).toEqual([]);
    });
  }
});
