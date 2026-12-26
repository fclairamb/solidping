import { describe, expect, test } from "bun:test";

import { redirectPage, servedPath } from "./oldDocsPath";

describe("servedPath", () => {
  test.each([
    ["index.html", "/"],
    ["intro.html", "/intro"],
    ["features/mcp.html", "/features/mcp"],
    ["features/3d-printers/index.html", "/features/3d-printers"],
    ["fr/index.html", "/fr"],
    ["fr/intro.html", "/fr/intro"],
    ["api/reindex.html", "/api/reindex"],
  ])("%s is served at %s", (file, path) => {
    expect(servedPath(file)).toBe(path);
  });
});

describe("redirectPage", () => {
  const html = redirectPage("/features/mcp", "https://docs.solidping.io");

  test("keeps the query string and the hash", () => {
    expect(html).toContain('location.replace("/features/mcp" + location.search + location.hash)');
  });

  test("works without JavaScript and names the canonical page", () => {
    expect(html).toContain('content="0; url=/features/mcp"');
    expect(html).toContain('<link rel="canonical" href="https://docs.solidping.io/features/mcp">');
  });
});
