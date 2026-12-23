import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";

// Issue #1517: install templates and guides sent users to a terminal to
// generate SP_AUTH_JWT_SECRET, a value the server generates and stores by
// itself. The server ignores it since v0.77.0 (issue #1681): the docs must say
// so, and must not tell users to set it.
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

  test("the JWT section describes the two key rings and the removal of the variable", () => {
    const en = read("docs/configuration/authentication.md");
    expect(en).toContain("two key rings");
    expect(en).toContain("signing-keys rotate --type session");
    expect(en).toContain("Removed in v0.77.0");
    expect(en).toContain("Start v0.76.x once before v0.77.0");
    expect(en).not.toContain("is deprecated");
    const fr = read("i18n/fr/docusaurus-plugin-content-docs/current/configuration/authentication.md");
    expect(fr).toContain("deux trousseaux");
    expect(fr).toContain("signing-keys rotate --type session");
    expect(fr).toContain("Supprimé dans v0.77.0");
    expect(fr).toContain("Démarrez v0.76.x une fois avant v0.77.0");
    expect(fr).not.toContain("est obsolète");
  });
});
