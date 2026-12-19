import { describe, expect, it } from "vitest";
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { join, relative } from "node:path";

// Docs links (components/shared/docs-link.tsx) are wired only where a
// genuinely relevant docs page exists, never as a forced link to the docs intro.
// PageHeader rendering a `docsHref` as a link is pinned by
// components/shared/page-header.test.tsx; this file pins WHICH page links
// WHERE, and that every docs path the dashboard links to is a real page of the
// docs site (web/docs/docs). The per-type check detail link is pinned by
// server/internal/checkers/registry/docs_anchor_test.go and exercised in the
// browser by e2e/docs-links.spec.ts.

const SRC = __dirname;
const ROUTES = join(SRC, "routes");
const DOCS = join(SRC, "..", "..", "docs", "docs");

function read(path: string): string {
  return readFileSync(join(ROUTES, path), "utf8");
}

function sourceFiles(dir: string): string[] {
  const out: string[] = [];
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) {
      out.push(...sourceFiles(path));
    } else if (/\.(ts|tsx)$/.test(entry.name) && !/\.test\.tsx?$/.test(entry.name)) {
      out.push(path);
    }
  }
  return out;
}

describe("docs links per page", () => {
  // [route file, the docs link it must render]
  const pages: [string, string][] = [
    ["orgs/$org/status-pages.index.tsx", 'docsHref="https://docs.solidping.io/features/status-pages"'],
    ["orgs/$org/slos.index.tsx", 'docsHref="https://docs.solidping.io/features/slos"'],
    ["orgs/$org/checks.$checkUid.badges.tsx", 'docsHref="https://docs.solidping.io/features/status-badges"'],
    ["orgs/$org/organization.discovery.index.tsx", 'docsHref="https://docs.solidping.io/features/discovery"'],
    ["orgs/$org/events.tsx", 'docsHref="https://docs.solidping.io/features/events"'],
    ["orgs/$org/organization.audit.tsx", '<DocsLink href="https://docs.solidping.io/features/audit-log" />'],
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
    expect(source).toContain('<DocsLink href="https://docs.solidping.io/features/check-dependencies" />');
  });

  it("the checks list puts its check-types docs entry in the more-actions menu, not the header", () => {
    const source = read("orgs/$org/checks.index.tsx");
    expect(source).toContain(
      '<a href="https://docs.solidping.io/features/check-types" target="_blank" rel="noreferrer" data-testid="check-types-docs-link">',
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

describe("inline docs links on settings screens (#1519)", () => {
  // A settings card or check-form section that a viewer could not explain on
  // the spot links to the docs page that does: [source file, href, testid].
  const cards: [string, string, string][] = [
    ["components/shared/check-form.tsx", "https://docs.solidping.io/features/incidents#thresholds", "incident-tracking-docs-link"],
    ["components/shared/check-form.tsx", "https://docs.solidping.io/features/incidents#degraded", "degraded-docs-link"],
    ["routes/orgs/$org/organization.settings.tsx", "https://docs.solidping.io/features/traceroute-diagnostics", "org-traceroute-docs-link"],
    ["routes/orgs/$org/organization.settings.tsx", "https://docs.solidping.io/features/maintenance-windows#dashboard-availability", "org-availability-maintenance-docs-link"],
    ["routes/orgs/$org/organization.settings.tsx", "https://docs.solidping.io/features/incidents#reminders", "org-reminders-docs-link"],
    ["routes/orgs/$org/server.mail.tsx", "https://docs.solidping.io/configuration/notifications#email-smtp", "server-mail-docs-link"],
    ["routes/orgs/$org/server.email-inbox.tsx", "https://docs.solidping.io/features/check-types#email-reception-passive-inbox", "server-email-inbox-docs-link"],
    ["routes/orgs/$org/server.notifications.tsx", "https://docs.solidping.io/configuration/operator-notifications", "server-notifications-docs-link"],
    ["routes/orgs/$org/server.analytics.tsx", "https://docs.solidping.io/configuration/analytics", "server-analytics-docs-link"],
    ["routes/orgs/$org/server.aggregation.tsx", "https://docs.solidping.io/configuration/data-retention", "server-aggregation-docs-link"],
    ["routes/orgs/$org/server.performance.tsx", "https://docs.solidping.io/configuration/worker-sizing", "server-performance-docs-link"],
    ["routes/orgs/$org/server.slack.tsx", "https://docs.solidping.io/configuration/notifications#slack", "server-slack-docs-link"],
    ["routes/orgs/$org/server.discord.tsx", "https://docs.solidping.io/configuration/notifications#discord", "server-discord-docs-link"],
    ["routes/orgs/$org/server.hashing.tsx", "https://docs.solidping.io/configuration/authentication#password-hashing", "server-hashing-docs-link"],
  ];

  // Docusaurus heading ids: an explicit `{#id}`, else the slugged title.
  function headingIds(markdown: string): Set<string> {
    const ids = new Set<string>();
    for (const match of markdown.matchAll(/^#{1,6}\s+(.*)$/gm)) {
      const explicit = /\{#([\w-]+)\}\s*$/.exec(match[1]);
      if (explicit) {
        ids.add(explicit[1]);
        continue;
      }
      ids.add(
        match[1]
          .toLowerCase()
          .replace(/[^\p{L}\p{N}\s-]/gu, "")
          .trim()
          .replace(/\s+/g, "-"),
      );
    }
    return ids;
  }

  for (const [file, href, testId] of cards) {
    it(`${file} links ${testId} to ${href}`, () => {
      const source = readFileSync(join(SRC, file), "utf8");
      // String search rather than a RegExp built from the URL: the href is not a pattern.
      const hrefAt = source.indexOf(`href="${href}"`);
      expect(hrefAt, `no href="${href}" in ${file}`).toBeGreaterThan(-1);
      expect(source.slice(0, hrefAt)).toMatch(/<DocsLink\s+$/);
      expect(source.slice(hrefAt, source.indexOf(">", hrefAt))).toContain(`testId="${testId}"`);
    });

    it(`${href} resolves to a docs page and heading`, () => {
      const [path, anchor] = href.replace(/^https:\/\/docs\.solidping\.io\//, "").split("#");
      const page = [".md", ".mdx", "/index.md", "/index.mdx"]
        .map((ext) => join(DOCS, path + ext))
        .find((candidate) => existsSync(candidate));
      expect(page, `${href} has no markdown under web/docs/docs`).toBeDefined();
      if (anchor) {
        expect(headingIds(readFileSync(page!, "utf8"))).toContain(anchor);
      }
    });
  }
});

describe("docs link targets", () => {
  // Generated at docs build time rather than written as markdown (see the
  // root AGENTS.md "Docs site" section).
  const GENERATED = new Set(["https://docs.solidping.io/api", "https://docs.solidping.io/changelog"]);

  const links = new Map<string, string>();
  for (const file of sourceFiles(SRC)) {
    const source = readFileSync(file, "utf8");
    for (const match of source.matchAll(/["'`](https:\/\/docs\.solidping\.io\/[^"'`$#]*)/g)) {
      links.set(match[1].replace(/\/$/, ""), relative(SRC, file));
    }
  }

  it("finds the dashboard's docs links", () => {
    // Anti-vacuity: an extraction regex that matched nothing would pass below.
    expect(links.size).toBeGreaterThan(10);
  });

  for (const [link, file] of links) {
    it(`${link} (${file}) is a page of the docs site`, () => {
      if (GENERATED.has(link)) return;
      const path = join(DOCS, link.replace(/^https:\/\/docs\.solidping\.io\//, ""));
      const exists = [".md", ".mdx", "/index.md", "/index.mdx"].some((ext) =>
        existsSync(path + ext),
      );
      expect(exists, `${link} has no markdown under web/docs/docs`).toBe(true);
    });
  }
});
