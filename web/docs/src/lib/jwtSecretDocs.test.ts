import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";

// Issue #1517: install templates and guides sent users to a terminal to
// generate SP_AUTH_JWT_SECRET, a value the server generates and stores by
// itself. The docs must say it can be left empty, and must not tell users to
// always set it.
const siteDir = join(import.meta.dir, "..", "..");
const pages = [
  "docs/configuration/authentication.md",
  "docs/configuration/index.md",
  "i18n/fr/docusaurus-plugin-content-docs/current/configuration/authentication.md",
  "i18n/fr/docusaurus-plugin-content-docs/current/configuration/index.md",
];

const read = (page: string) => readFileSync(join(siteDir, page), "utf8");

describe("JWT secret docs", () => {
  for (const page of pages) {
    test(`${page} never asks to always set SP_AUTH_JWT_SECRET`, () => {
      const text = read(page);
      expect(text).not.toMatch(/Always set `SP_AUTH_JWT_SECRET`/);
      expect(text).not.toMatch(/Définissez toujours `SP_AUTH_JWT_SECRET`/);
      expect(text).not.toMatch(/Set `SP_AUTH_JWT_SECRET` to a strong random value/);
      expect(text).not.toMatch(/Définissez `SP_AUTH_JWT_SECRET` à une valeur aléatoire forte/);
    });
  }

  test("the JWT section describes the two key rings and the deprecation", () => {
    const en = read("docs/configuration/authentication.md");
    expect(en).toContain("two key rings");
    expect(en).toContain("signing-keys rotate --type session");
    expect(en).toContain("`SP_AUTH_JWT_SECRET` is deprecated");
    const fr = read("i18n/fr/docusaurus-plugin-content-docs/current/configuration/authentication.md");
    expect(fr).toContain("deux trousseaux");
    expect(fr).toContain("signing-keys rotate --type session");
    expect(fr).toContain("`SP_AUTH_JWT_SECRET` est obsolète");
  });
});
