import { describe, expect, it } from "vitest";
import { readFileSync } from "node:fs";
import { join } from "node:path";

// Docs links (components/shared/docs-link.tsx) are wired only where a
// genuinely relevant docs page exists, never as a forced link to /docs/intro.
// PageHeader rendering a `docsHref` as a link is pinned by
// components/shared/page-header.test.tsx; this file pins WHICH page links
// WHERE. The docs site is the fclairamb/solidping-docs repository: nothing
// here checks that a linked page exists there, so check it by hand when adding
// a link. The per-type check detail link is exercised in the browser by
// e2e/docs-links.spec.ts.

const SRC = __dirname;
const ROUTES = join(SRC, "routes");

function read(path: string): string {
  return readFileSync(join(ROUTES, path), "utf8");
}

describe("docs links per page", () => {
  // [route file, the docs link it must render]
  const pages: [string, string][] = [
    ["orgs/$org/status-pages.index.tsx", 'docsHref="/docs/features/status-pages"'],
    ["orgs/$org/slos.index.tsx", 'docsHref="/docs/features/slos"'],
    ["orgs/$org/checks.$checkUid.badges.tsx", 'docsHref="/docs/features/status-badges"'],
    ["orgs/$org/organization.discovery.index.tsx", 'docsHref="/docs/features/discovery"'],
    ["orgs/$org/events.tsx", 'docsHref="/docs/features/events"'],
    ["orgs/$org/organization.audit.tsx", '<DocsLink href="/docs/features/audit-log" />'],
  ];

  for (const [file, link] of pages) {
    it(`${file} links to its docs page`, () => {
      expect(read(file)).toContain(link);
    });
  }

  it("the check page's Dependencies card links to the dependencies docs page", () => {
    const source = readFileSync(
      join(SRC, "components", "checks", "dependencies-card.tsx"),
      "utf8",
    );
    expect(source).toContain('<DocsLink href="/docs/features/check-dependencies" />');
  });

  it("the checks list puts its check-types docs entry in the more-actions menu, not the header", () => {
    const source = read("orgs/$org/checks.index.tsx");
    expect(source).toContain(
      '<a href="/docs/features/check-types" target="_blank" rel="noreferrer" data-testid="check-types-docs-link">',
    );
    expect(source).not.toContain("docsHref=");
    expect(source).not.toContain("<DocsLink");
  });

  it("the jobs pages, which have no docs page, render no docs link", () => {
    for (const file of ["orgs/$org/jobs.tsx", "orgs/$org/jobs.index.tsx"]) {
      const source = read(file);
      expect(source, file).not.toContain("docsHref");
      expect(source, file).not.toContain("DocsLink");
    }
  });
});
