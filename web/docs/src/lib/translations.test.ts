import { describe, expect, test } from "bun:test";

import {
  MANIFEST_GENERATOR,
  checkManifest,
  compareHeadings,
  compareTranslation,
  extractCodeFences,
  extractHeadings,
  extractLinkTargets,
  isTranslatableDocPath,
  sourceHash,
  translationFilePath,
  type TranslationManifest,
} from "./translations";

describe("isTranslatableDocPath", () => {
  test("authored guides are translatable", () => {
    expect(isTranslatableDocPath("intro.md")).toBe(true);
    expect(isTranslatableDocPath("installation/docker.md")).toBe(true);
    expect(isTranslatableDocPath("sdks/index.mdx")).toBe(true);
    expect(isTranslatableDocPath("tour.mdx")).toBe(true);
  });

  test("generated and internal docs are excluded", () => {
    expect(isTranslatableDocPath("api/get-version.api.mdx")).toBe(false);
    expect(isTranslatableDocPath("api/solidping-api.info.mdx")).toBe(false);
    expect(isTranslatableDocPath("changelog.md")).toBe(false);
    expect(isTranslatableDocPath("internal/agent-websocket-protocol.md")).toBe(false);
  });

  test("non-markdown files are excluded", () => {
    expect(isTranslatableDocPath("installation/_category_.json")).toBe(false);
    expect(isTranslatableDocPath("intro.md.bak")).toBe(false);
  });
});

describe("sourceHash", () => {
  test("is stable and CRLF-insensitive", () => {
    expect(sourceHash("a\nb\n")).toBe(sourceHash("a\r\nb\r\n"));
    expect(sourceHash("a\nb\n")).not.toBe(sourceHash("a\nc\n"));
    expect(sourceHash("a")).toMatch(/^sha256:[0-9a-f]{64}$/);
  });

  test("ignores the SolidPing image tag, and only that", () => {
    const page = (image: string) => `Pin \`${image}\` to stay on a version.\n`;
    const pinned = sourceHash(page("ghcr.io/fclairamb/solidping:0.77"));
    expect(sourceHash(page("ghcr.io/fclairamb/solidping:0.78"))).toBe(pinned);
    expect(sourceHash(page("ghcr.io/fclairamb/solidping:0.78.1"))).toBe(pinned);
    expect(sourceHash(page("ghcr.io/fclairamb/solidping:latest"))).not.toBe(pinned);
    expect(sourceHash(page("ghcr.io/acme/other:0.77"))).not.toBe(pinned);
  });
});

describe("translationFilePath", () => {
  test("mirrors the docs path under the locale's plugin content dir", () => {
    expect(translationFilePath("fr", "installation/docker.md")).toBe(
      "i18n/fr/docusaurus-plugin-content-docs/current/installation/docker.md",
    );
  });
});

describe("checkManifest", () => {
  const manifest = (files: TranslationManifest["files"]): TranslationManifest => ({
    generator: MANIFEST_GENERATOR,
    locale: "fr",
    files,
  });

  test("a complete, up-to-date translation set has no errors or warnings", () => {
    const result = checkManifest({
      locale: "fr",
      sources: [{ path: "intro.md", hash: "sha256:src" }],
      translations: [{ path: "intro.md", hash: "sha256:fr" }],
      manifest: manifest({ "intro.md": { sourceHash: "sha256:src", translatedHash: "sha256:fr" } }),
    });

    expect(result).toEqual({ errors: [], warnings: [], missing: [], stale: [] });
  });

  test("a stale source hash is a warning and is reported as stale", () => {
    const result = checkManifest({
      locale: "fr",
      sources: [{ path: "intro.md", hash: "sha256:new" }],
      translations: [{ path: "intro.md", hash: "sha256:fr" }],
      manifest: manifest({ "intro.md": { sourceHash: "sha256:old", translatedHash: "sha256:fr" } }),
    });

    expect(result.errors).toEqual([]);
    expect(result.stale).toEqual(["intro.md"]);
    expect(result.warnings.join("\n")).toContain("stale translation");
  });

  test("an untranslated authored page is a warning and is reported as missing", () => {
    const result = checkManifest({
      locale: "fr",
      sources: [
        { path: "intro.md", hash: "sha256:src" },
        { path: "guides/3d-printers.md", hash: "sha256:src2" },
      ],
      translations: [{ path: "intro.md", hash: "sha256:fr" }],
      manifest: manifest({ "intro.md": { sourceHash: "sha256:src", translatedHash: "sha256:fr" } }),
    });

    expect(result.errors).toEqual([]);
    expect(result.missing).toEqual(["guides/3d-printers.md"]);
    expect(result.warnings.join("\n")).toContain("untranslated page");
  });

  test("a translation edited without updating the manifest is an error", () => {
    const result = checkManifest({
      locale: "fr",
      sources: [{ path: "intro.md", hash: "sha256:src" }],
      translations: [{ path: "intro.md", hash: "sha256:edited" }],
      manifest: manifest({ "intro.md": { sourceHash: "sha256:src", translatedHash: "sha256:fr" } }),
    });

    expect(result.errors.join("\n")).toContain("changed after its manifest entry");
  });

  test("a manifest entry without a translation file is an error", () => {
    const result = checkManifest({
      locale: "fr",
      sources: [{ path: "intro.md", hash: "sha256:src" }],
      translations: [],
      manifest: manifest({ "intro.md": { sourceHash: "sha256:src", translatedHash: "sha256:fr" } }),
    });

    expect(result.errors.join("\n")).toContain("no translation file");
    expect(result.missing).toEqual(["intro.md"]);
  });

  test("an unregistered translation file is an error", () => {
    const result = checkManifest({
      locale: "fr",
      sources: [{ path: "intro.md", hash: "sha256:src" }],
      translations: [{ path: "intro.md", hash: "sha256:fr" }],
      manifest: manifest({}),
    });

    expect(result.errors.join("\n")).toContain("not registered in the fr manifest");
  });

  test("a translation with no translatable source is an error", () => {
    const result = checkManifest({
      locale: "fr",
      sources: [],
      translations: [{ path: "api/get-version.api.mdx", hash: "sha256:x" }],
      manifest: manifest({}),
    });

    expect(result.errors.join("\n")).toContain("no translatable source document");
  });

  test("a manifest for another locale is an error", () => {
    const result = checkManifest({
      locale: "de",
      sources: [],
      translations: [],
      manifest: manifest({}),
    });

    expect(result.errors.join("\n")).toContain('manifest locale "fr"');
  });

  test("an unknown manifest generator is an error", () => {
    const result = checkManifest({
      locale: "fr",
      sources: [],
      translations: [],
      manifest: { generator: "some-other-format/9", locale: "fr", files: {} },
    });

    expect(result.errors.join("\n")).toContain('manifest generator "some-other-format/9"');
  });
});

describe("extractLinkTargets", () => {
  test("collects markdown links, images, href attributes and reference definitions", () => {
    const markdown = [
      "[Docker](/docs/installation/docker)",
      "![logo](/img/logo.png)",
      '<a href="https://solidping.io">site</a>',
      "[docs]: /docs/intro",
      "[relative](../features/mcp.md)",
    ].join("\n");

    expect(extractLinkTargets(markdown)).toEqual([
      "../features/mcp.md",
      "/docs/installation/docker",
      "/docs/intro",
      "/img/logo.png",
      "https://solidping.io",
    ]);
  });
});

describe("extractCodeFences", () => {
  test("captures fenced blocks with their markers, in order", () => {
    const markdown = [
      "text",
      "```bash",
      "sp checks list",
      "```",
      "prose",
      "~~~yaml",
      "a: 1",
      "~~~",
    ].join("\n");

    expect(extractCodeFences(markdown)).toEqual([
      "```bash\nsp checks list\n```",
      "~~~yaml\na: 1\n~~~",
    ]);
  });

  test("ignore inline backticks and unclosed fences", () => {
    expect(extractCodeFences("use `sp` here")).toEqual([]);
    expect(extractCodeFences("```bash\nno end")).toEqual([]);
  });
});

describe("extractHeadings", () => {
  test("collects h2-h6 outside code fences with explicit anchors", () => {
    const markdown = [
      "# Page title",
      "## First",
      "### Second {#custom}",
      "```bash",
      "## not a heading",
      "```",
      "## Third",
    ].join("\n");

    expect(extractHeadings(markdown)).toEqual([
      { level: 2, text: "First", explicitAnchor: undefined },
      { level: 3, text: "Second", explicitAnchor: "custom" },
      { level: 2, text: "Third", explicitAnchor: undefined },
    ]);
  });
});

describe("compareHeadings", () => {
  const source = ["# Title", "## First", "### Second {#custom}"].join("\n");
  const goodFrench = ["# Titre", "## Premier {#first}", "### Deuxième {#custom}"].join("\n");

  test("a structurally identical translation with pinned anchors passes", () => {
    expect(compareHeadings(source, goodFrench)).toEqual([]);
  });

  test("a missing heading is reported", () => {
    const translation = ["# Titre", "## Premier {#first}"].join("\n");
    expect(compareHeadings(source, translation).join("\n")).toContain("heading count differs");
  });

  test("a changed heading level is reported", () => {
    const translation = ["# Titre", "## Premier {#first}", "## Deuxième {#custom}"].join("\n");
    expect(compareHeadings(source, translation).join("\n")).toContain("level differs");
  });

  test("an unpinned translated heading is reported", () => {
    const translation = ["# Titre", "## Premier", "### Deuxième {#custom}"].join("\n");
    expect(compareHeadings(source, translation).join("\n")).toContain("no explicit {#anchor}");
  });

  test("an explicit English anchor that was changed is reported", () => {
    const translation = ["# Titre", "## Premier {#first}", "### Deuxième {#autre}"].join("\n");
    expect(compareHeadings(source, translation).join("\n")).toContain('differs from the English anchor "{custom}"');
  });
});

describe("compareTranslation", () => {
  const source = [
    "# Intro",
    "Read the [Docker guide](/docs/installation/docker).",
    "```bash",
    "docker run solidping",
    "```",
  ].join("\n");

  const goodFrench = [
    "# Introduction",
    "Lisez le [guide Docker](/docs/installation/docker).",
    "```bash",
    "docker run solidping",
    "```",
  ].join("\n");

  test("a faithful translation passes", () => {
    expect(compareTranslation(source, goodFrench, "fr")).toEqual({
      linkErrors: [],
      fenceErrors: [],
    });
  });

  test("a dropped or altered link target fails", () => {
    const translation = goodFrench.replace("/docs/installation/docker", "/docs/installation/kubernetes");
    const result = compareTranslation(source, translation, "fr");
    expect(result.linkErrors.join("\n")).toContain("missing from translation");
    expect(result.linkErrors.join("\n")).toContain("unexpected link target");
  });

  test("a translated (modified) code fence fails", () => {
    const translation = goodFrench.replace("docker run solidping", "docker run solidping --detach");
    const result = compareTranslation(source, translation, "fr");
    expect(result.fenceErrors).toHaveLength(1);
    expect(result.fenceErrors[0]).toContain("fenced code block #1 differs");
  });

  test("a code fence that only differs by the SolidPing image tag passes", () => {
    const fence = (tag: string) => `\`\`\`yaml\nimage: ghcr.io/fclairamb/solidping:${tag}\n\`\`\`\n`;
    expect(compareTranslation(fence("0.78"), fence("0.77"), "fr").fenceErrors).toEqual([]);
  });

  test("a missing or extra fence fails", () => {
    const withoutFence = goodFrench.replace(/```bash\n.*\n```/s, "");
    expect(compareTranslation(source, withoutFence, "fr").fenceErrors.join("\n")).toContain("missing");

    const extraFence = `${goodFrench}\n\`\`\`bash\necho extra\n\`\`\``;
    expect(compareTranslation(source, extraFence, "fr").fenceErrors.join("\n")).toContain("extra");
  });
});
