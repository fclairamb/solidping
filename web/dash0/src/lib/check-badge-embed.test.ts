/**
 * @vitest-environment jsdom
 */
import { describe, expect, it } from "vitest";

import { buildCheckBadgeEmbed } from "./check-badge-embed";

const badgeUrl =
  "https://acme.example/api/v1/orgs/acme/checks/api/badges/status?period=7d&style=flat";

describe("buildCheckBadgeEmbed", () => {
  it("keeps the snippets of a plain name unchanged", () => {
    const { markdownCode, htmlCode, objectCode } = buildCheckBadgeEmbed(
      "API health",
      badgeUrl,
    );
    expect(markdownCode).toBe(`![API health badge](${badgeUrl})`);
    expect(htmlCode).toBe(`<img src="${badgeUrl}" alt="API health badge" />`);
    expect(objectCode).toBe(`<object type="image/svg+xml" data="${badgeUrl}">
  <img src="${badgeUrl}" alt="API health badge" />
</object>`);
  });

  it("escapes a name that tries to break out of the alt attribute", () => {
    const name = `x" onerror="alert(1)" a="<script>&`;
    const { htmlCode, objectCode } = buildCheckBadgeEmbed(name, badgeUrl);

    const alt = htmlCode.slice(
      htmlCode.indexOf('alt="') + 5,
      htmlCode.lastIndexOf('"'),
    );
    expect(alt).not.toContain('"');
    expect(alt).not.toContain("<");

    const doc = new DOMParser().parseFromString(htmlCode, "text/html");
    const imgs = doc.body.querySelectorAll("img");
    expect(imgs).toHaveLength(1);
    expect(imgs[0].getAttributeNames().sort()).toEqual(["alt", "src"]);
    expect(imgs[0].getAttribute("alt")).toBe(`${name} badge`);
    expect(doc.body.querySelector("script")).toBeNull();

    const objDoc = new DOMParser().parseFromString(objectCode, "text/html");
    expect(objDoc.body.querySelectorAll("object")).toHaveLength(1);
    expect(objDoc.body.querySelectorAll("img")).toHaveLength(1);
    expect(
      objDoc.body.querySelector("img")?.getAttributeNames().sort(),
    ).toEqual(["alt", "src"]);
    expect(objDoc.body.querySelector("script")).toBeNull();
  });

  it("keeps the badge URL as the Markdown link target for a name with brackets", () => {
    const { markdownCode } = buildCheckBadgeEmbed(
      "evil](https://attacker.example) [x",
      badgeUrl,
    );
    expect(markdownCode).toBe(
      `![evil\\](https://attacker.example) \\[x badge](${badgeUrl})`,
    );
    // The first unescaped `](` is the one right before the badge URL.
    const match = /^!\[((?:\\.|[^\\\]])*)\]\(([^)]*)\)$/.exec(markdownCode);
    expect(match?.[2]).toBe(badgeUrl);
  });
});
